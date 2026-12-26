package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newUnifiedTestMux() *http.ServeMux {
	srv := NewServer(createTestIndexer())
	h := NewHTTPTransport(srv)
	mux := http.NewServeMux()
	h.Mount(mux, "/mcp")
	return mux
}

func TestUnifiedEndpoint_Metadata(t *testing.T) {
	mux := newUnifiedTestMux()

	req := httptest.NewRequest(http.MethodGet, "/mcp", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on GET /mcp, got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("expected JSON metadata, got Content-Type %q", ct)
	}

	var info struct {
		Endpoint  string            `json:"endpoint"`
		Endpoints map[string]string `json:"endpoints"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &info); err != nil {
		t.Fatalf("invalid metadata JSON: %v", err)
	}
	if info.Endpoint != "/mcp" {
		t.Errorf("expected unified endpoint /mcp, got %q", info.Endpoint)
	}
	if got := info.Endpoints["mcp"]; got != "/mcp" {
		t.Errorf("expected endpoints.mcp=/mcp, got %q", got)
	}
	for _, legacy := range []string{"legacy_sse", "legacy_message", "health"} {
		if info.Endpoints[legacy] == "" {
			t.Errorf("expected endpoints.%s to be advertised", legacy)
		}
	}
}

func TestUnifiedEndpoint_JSONRPCPost(t *testing.T) {
	mux := newUnifiedTestMux()

	body := `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on POST /mcp, got %d: %s", w.Code, w.Body.String())
	}

	var resp Response
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON-RPC response: %v", err)
	}
	if resp.Error != nil {
		t.Fatalf("unexpected JSON-RPC error: %+v", resp.Error)
	}
	if resp.Result == nil {
		t.Fatal("expected non-nil result for ping over unified endpoint")
	}
}

func TestUnifiedEndpoint_Options(t *testing.T) {
	mux := newUnifiedTestMux()

	req := httptest.NewRequest(http.MethodOptions, "/mcp", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on OPTIONS /mcp, got %d", w.Code)
	}
	if got := w.Header().Get("Access-Control-Allow-Methods"); !strings.Contains(got, "POST") {
		t.Errorf("expected POST in Access-Control-Allow-Methods, got %q", got)
	}
}

func TestUnifiedEndpoint_UnknownSubpath(t *testing.T) {
	mux := newUnifiedTestMux()

	req := httptest.NewRequest(http.MethodGet, "/mcp/does-not-exist", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on unknown /mcp subpath, got %d", w.Code)
	}
}

// readSSEEndpoint opens an SSE stream against path and returns the endpoint URI
// advertised in the first "event: endpoint" frame.
func readSSEEndpoint(t *testing.T, serverURL, path, accept string) string {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, serverURL+path, nil)
	if err != nil {
		t.Fatalf("failed to build request: %v", err)
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("failed to open SSE stream %s: %v", path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on SSE stream %s, got %d", path, resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("expected text/event-stream on %s, got %q", path, ct)
	}

	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data: ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "data: "))
		}
	}
	if err := scanner.Err(); err != nil && err != io.EOF {
		t.Fatalf("failed reading SSE stream %s: %v", path, err)
	}
	t.Fatalf("no endpoint frame received on SSE stream %s", path)
	return ""
}

func TestUnifiedEndpoint_SSEStream(t *testing.T) {
	server := httptest.NewServer(newUnifiedTestMux())
	defer server.Close()

	endpoint := readSSEEndpoint(t, server.URL, "/mcp", "text/event-stream")
	if !strings.HasPrefix(endpoint, "/mcp?sessionId=") {
		t.Fatalf("expected unified SSE endpoint /mcp?sessionId=..., got %q", endpoint)
	}
}

func TestUnifiedEndpoint_LegacyAliasesPreserved(t *testing.T) {
	server := httptest.NewServer(newUnifiedTestMux())
	defer server.Close()

	endpoint := readSSEEndpoint(t, server.URL, "/mcp/sse", "text/event-stream")
	if !strings.HasPrefix(endpoint, "/mcp/message?sessionId=") {
		t.Fatalf("expected legacy SSE endpoint /mcp/message?sessionId=..., got %q", endpoint)
	}
}
