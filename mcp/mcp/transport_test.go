package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// sseEvent is one parsed server-sent event.
type sseEvent struct {
	Event string
	Data  string
}

// sseClient is a minimal real SSE client used by the transport tests.
type sseClient struct {
	resp     *http.Response
	r        *bufio.Reader
	cancel   context.CancelFunc
	endpoint string
}

func openSSE(t *testing.T, base string) *sseClient {
	t.Helper()
	c, status := tryOpenSSE(t, base)
	if c == nil {
		t.Fatalf("GET /mcp/sse = %d, want 200", status)
	}
	return c
}

func tryOpenSSE(t *testing.T, base string) (*sseClient, int) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/mcp/sse", nil)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatalf("open SSE: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		cancel()
		return nil, resp.StatusCode
	}
	c := &sseClient{resp: resp, r: bufio.NewReader(resp.Body), cancel: cancel}
	ev, err := c.next()
	if err != nil || ev.Event != "endpoint" {
		t.Fatalf("first event = %+v, %v; want endpoint", ev, err)
	}
	c.endpoint = ev.Data
	return c, resp.StatusCode
}

// next returns the next event, skipping keepalive comments.
func (c *sseClient) next() (sseEvent, error) {
	var ev sseEvent
	for {
		line, err := c.r.ReadString('\n')
		if err != nil {
			return ev, err
		}
		line = strings.TrimRight(line, "\r\n")
		switch {
		case line == "":
			if ev.Event != "" || ev.Data != "" {
				return ev, nil
			}
		case strings.HasPrefix(line, ":"):
		case strings.HasPrefix(line, "event: "):
			ev.Event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			ev.Data = strings.TrimPrefix(line, "data: ")
		}
	}
}

func (c *sseClient) close() {
	c.cancel()
	c.resp.Body.Close()
}

func post(t *testing.T, url, body string) *http.Response {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	return resp
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func newTransportServer(t *testing.T, limits HTTPLimits) (*HTTPTransport, *httptest.Server) {
	t.Helper()
	tr := NewHTTPTransportWithLimits(NewServer(createTestIndexer()), limits)
	mux := http.NewServeMux()
	tr.Mount(mux, "/mcp")
	ts := httptest.NewServer(mux)
	t.Cleanup(func() {
		tr.Close()
		ts.Close()
	})
	return tr, ts
}

func TestSSE_DeliversEveryResponseInOrder(t *testing.T) {
	tr, ts := newTransportServer(t, HTTPLimits{})
	c := openSSE(t, ts.URL)
	defer c.close()
	if !strings.HasPrefix(c.endpoint, "/mcp/message?sessionId=") {
		t.Fatalf("endpoint = %q", c.endpoint)
	}

	const n = 20
	for i := 1; i <= n; i++ {
		resp := post(t, ts.URL+c.endpoint, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"ping"}`, i))
		resp.Body.Close()
		if resp.StatusCode != http.StatusAccepted {
			t.Fatalf("POST %d = %d, want 202", i, resp.StatusCode)
		}
	}
	// A notification is accepted without a delivered response.
	resp := post(t, ts.URL+c.endpoint, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("notification = %d, want 202", resp.StatusCode)
	}

	for i := 1; i <= n; i++ {
		ev, err := c.next()
		if err != nil {
			t.Fatalf("read event %d: %v", i, err)
		}
		var r Response
		if err := json.Unmarshal([]byte(ev.Data), &r); err != nil {
			t.Fatalf("decode event %d: %v", i, err)
		}
		if ev.Event != "message" || r.ID != float64(i) {
			t.Fatalf("event %d = %s id=%v, want message id=%d", i, ev.Event, r.ID, i)
		}
	}
	if got := tr.Metrics().SessionsOpened; got != 1 {
		t.Errorf("sessions_opened = %d, want 1", got)
	}
}

func TestSSE_CleanupOnNormalDisconnect(t *testing.T) {
	tr, ts := newTransportServer(t, HTTPLimits{})
	c := openSSE(t, ts.URL)
	waitFor(t, "session registration", func() bool { return tr.ActiveSessions() == 1 })
	c.close()
	waitFor(t, "session cleanup", func() bool { return tr.ActiveSessions() == 0 })
	if tr.Metrics().Disconnects < 1 {
		t.Error("disconnect was not counted")
	}
	// The stale session ID is rejected explicitly, not silently accepted.
	resp := post(t, ts.URL+c.endpoint, `{"jsonrpc":"2.0","id":1,"method":"ping"}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("POST to closed session = %d, want 404", resp.StatusCode)
	}
}

func TestSSE_CleanupOnAbruptDisconnect(t *testing.T) {
	tr, ts := newTransportServer(t, HTTPLimits{KeepAlive: 10 * time.Millisecond})
	conn, err := net.Dial("tcp", strings.TrimPrefix(ts.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(conn, "GET /mcp/sse HTTP/1.1\r\nHost: test\r\nAccept: text/event-stream\r\n\r\n")
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil || !strings.Contains(line, "200") {
		t.Fatalf("status line = %q, %v", line, err)
	}
	waitFor(t, "session registration", func() bool { return tr.ActiveSessions() == 1 })
	conn.Close() // no FIN handshake from the client side of the protocol
	waitFor(t, "session cleanup after abrupt disconnect", func() bool { return tr.ActiveSessions() == 0 })
}

func TestSSE_IdleTimeoutClosesSession(t *testing.T) {
	tr, ts := newTransportServer(t, HTTPLimits{KeepAlive: 10 * time.Millisecond, SessionIdleTimeout: 40 * time.Millisecond})
	c := openSSE(t, ts.URL)
	defer c.close()
	for {
		if _, err := c.next(); err != nil {
			break // server ended the stream
		}
	}
	waitFor(t, "idle session cleanup", func() bool { return tr.ActiveSessions() == 0 })
	if tr.Metrics().IdleTimeouts != 1 {
		t.Errorf("idle_timeouts = %d, want 1", tr.Metrics().IdleTimeouts)
	}
}

func TestSSE_ShutdownClosesSessionsAndRejectsNewOnes(t *testing.T) {
	tr, ts := newTransportServer(t, HTTPLimits{})
	c := openSSE(t, ts.URL)
	defer c.close()
	tr.Close()
	if _, err := c.next(); err == nil {
		t.Fatal("expected the stream to end on shutdown")
	}
	waitFor(t, "shutdown cleanup", func() bool { return tr.ActiveSessions() == 0 })
	if _, status := tryOpenSSE(t, ts.URL); status != http.StatusServiceUnavailable {
		t.Fatalf("SSE after shutdown = %d, want 503", status)
	}
	if tr.Metrics().ShutdownCloses != 1 {
		t.Errorf("shutdown_closes = %d, want 1", tr.Metrics().ShutdownCloses)
	}
}

func TestSSE_ShutdownViaHTTPServer(t *testing.T) {
	tr := NewHTTPTransport(NewServer(createTestIndexer()))
	mux := http.NewServeMux()
	tr.Mount(mux, "/mcp")
	ts := httptest.NewUnstartedServer(mux)
	ts.Config.RegisterOnShutdown(tr.Close)
	ts.Start()
	c := openSSE(t, ts.URL)
	defer c.close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	start := time.Now()
	if err := ts.Config.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown blocked on SSE stream: %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("shutdown took %s", time.Since(start))
	}
	if tr.ActiveSessions() != 0 {
		t.Fatalf("active sessions after shutdown = %d", tr.ActiveSessions())
	}
}

func TestSSE_QueueSaturationIsExplicit(t *testing.T) {
	tr, ts := newTransportServer(t, HTTPLimits{SessionQueue: 1, EnqueueTimeout: 30 * time.Millisecond})
	// A session without an SSE writer: nothing drains the queue.
	s, err := tr.registerSession()
	if err != nil {
		t.Fatal(err)
	}
	defer tr.unregisterSession(s)
	url := ts.URL + "/mcp/message?sessionId=" + s.id

	first := post(t, url, `{"jsonrpc":"2.0","id":1,"method":"ping"}`)
	first.Body.Close()
	if first.StatusCode != http.StatusAccepted {
		t.Fatalf("first POST = %d, want 202", first.StatusCode)
	}
	second := post(t, url, `{"jsonrpc":"2.0","id":2,"method":"ping"}`)
	defer second.Body.Close()
	if second.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("saturated POST = %d, want 503", second.StatusCode)
	}
	if second.Header.Get("Retry-After") == "" {
		t.Error("saturated POST must carry Retry-After")
	}
	var body Response
	if err := json.NewDecoder(second.Body).Decode(&body); err != nil || body.Error == nil || body.Error.Code != CodeQueueSaturated || body.ID != float64(2) {
		t.Fatalf("saturation body = %+v, %v", body, err)
	}
	// The accepted response was enqueued, not dropped.
	select {
	case r := <-s.queue:
		if r.ID != float64(1) {
			t.Fatalf("queued id = %v, want 1", r.ID)
		}
	default:
		t.Fatal("accepted response is missing from the queue")
	}
	if tr.Metrics().QueueSaturated != 1 {
		t.Errorf("queue_saturated = %d, want 1", tr.Metrics().QueueSaturated)
	}
}

func TestSSE_ConcurrentSessionLimitIsReleased(t *testing.T) {
	tr, ts := newTransportServer(t, HTTPLimits{MaxSessions: 2})
	a := openSSE(t, ts.URL)
	b := openSSE(t, ts.URL)
	defer b.close()
	if _, status := tryOpenSSE(t, ts.URL); status != http.StatusServiceUnavailable {
		t.Fatalf("third session = %d, want 503", status)
	}
	a.close()
	waitFor(t, "slot release", func() bool { return tr.ActiveSessions() == 1 })
	c := openSSE(t, ts.URL)
	c.close()
	if tr.Metrics().SessionsRejected != 1 {
		t.Errorf("sessions_rejected = %d, want 1", tr.Metrics().SessionsRejected)
	}
}

// TestSSE_ConcurrentSessionsRace exercises many sessions, POSTs racing
// disconnects, and cleanup under the race detector.
func TestSSE_ConcurrentSessionsRace(t *testing.T) {
	tr, ts := newTransportServer(t, HTTPLimits{MaxSessions: 16, SessionQueue: 2, EnqueueTimeout: 20 * time.Millisecond})
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			c, status := tryOpenSSE(t, ts.URL)
			if c == nil {
				t.Errorf("session %d: status %d", i, status)
				return
			}
			var pw sync.WaitGroup
			for j := 0; j < 8; j++ {
				pw.Add(1)
				go func(j int) {
					defer pw.Done()
					resp, err := http.Post(ts.URL+c.endpoint, "application/json", strings.NewReader(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"ping"}`, j)))
					if err != nil {
						return
					}
					resp.Body.Close()
					switch resp.StatusCode {
					case http.StatusAccepted, http.StatusServiceUnavailable, http.StatusGone, http.StatusNotFound:
					default:
						t.Errorf("unexpected status %d", resp.StatusCode)
					}
				}(j)
			}
			if i%2 == 0 {
				c.close() // disconnect while POSTs are in flight
			}
			pw.Wait()
			c.close()
		}(i)
	}
	wg.Wait()
	waitFor(t, "all sessions released", func() bool { return tr.ActiveSessions() == 0 })
}

func TestHTTP_RequestValidation(t *testing.T) {
	_, ts := newTransportServer(t, HTTPLimits{MaxBodyBytes: 1024})
	do := func(method, path, ctype, accept, body string) int {
		req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		if ctype != "" {
			req.Header.Set("Content-Type", ctype)
		}
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	ping := `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	cases := []struct {
		name, method, path, ctype, accept, body string
		want                                    int
	}{
		{"sse POST", http.MethodPost, "/mcp/sse", "", "", "", http.StatusMethodNotAllowed},
		{"sse PUT", http.MethodPut, "/mcp/sse", "", "", "", http.StatusMethodNotAllowed},
		{"sse wrong Accept", http.MethodGet, "/mcp/sse", "", "application/json", "", http.StatusNotAcceptable},
		{"sse preflight", http.MethodOptions, "/mcp/sse", "", "", "", http.StatusNoContent},
		{"message GET", http.MethodGet, "/mcp/message", "", "", "", http.StatusMethodNotAllowed},
		{"message DELETE", http.MethodDelete, "/mcp/message", "", "", "", http.StatusMethodNotAllowed},
		{"message form body", http.MethodPost, "/mcp/message", "application/x-www-form-urlencoded", "", ping, http.StatusUnsupportedMediaType},
		{"message oversized", http.MethodPost, "/mcp/message", "application/json", "", `{"x":"` + strings.Repeat("A", 2048) + `"}`, http.StatusRequestEntityTooLarge},
		{"message invalid JSON", http.MethodPost, "/mcp/message", "application/json", "", "{", http.StatusBadRequest},
		{"message unknown session", http.MethodPost, "/mcp/message?sessionId=nope", "application/json", "", ping, http.StatusNotFound},
		{"message stateless", http.MethodPost, "/mcp/message", "application/json; charset=utf-8", "", ping, http.StatusOK},
		{"message notification", http.MethodPost, "/mcp/message", "application/json", "", `{"jsonrpc":"2.0","method":"notifications/initialized"}`, http.StatusAccepted},
		{"health POST", http.MethodPost, "/mcp/health", "", "", "", http.StatusMethodNotAllowed},
		{"ready POST", http.MethodPost, "/mcp/ready", "", "", "", http.StatusMethodNotAllowed},
		{"root PUT", http.MethodPut, "/mcp", "", "", "", http.StatusMethodNotAllowed},
		{"root GET info", http.MethodGet, "/mcp", "", "application/json", "", http.StatusOK},
		{"root GET stream probe", http.MethodGet, "/mcp", "", "text/event-stream", "", http.StatusMethodNotAllowed},
		{"root POST stateless", http.MethodPost, "/mcp", "application/json", "application/json, text/event-stream", ping, http.StatusOK},
	}
	for _, tc := range cases {
		if got := do(tc.method, tc.path, tc.ctype, tc.accept, tc.body); got != tc.want {
			t.Errorf("%s: %s %s = %d, want %d", tc.name, tc.method, tc.path, got, tc.want)
		}
	}
}
