package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
)

// The conformance fixture (testdata/contract/conformance.json) is executed
// through every transport: direct dispatch, stdio, stateless HTTP, and HTTP+SSE.
// The same file is meant to be replayed by krewire/krew's local MCP server for
// the protocol cases and tools both servers share.

type fixtureExpect struct {
	NoResponse         bool           `json:"no_response"`
	ErrorCode          *int           `json:"error_code"`
	ResultKeys         []string       `json:"result_keys"`
	ResultEquals       map[string]any `json:"result_equals"`
	IsError            *bool          `json:"is_error"`
	ErrorCategory      string         `json:"error_category"`
	StructuredNonempty []string       `json:"structured_nonempty"`
	StructuredEquals   map[string]any `json:"structured_equals"`
	MinItems           map[string]int `json:"min_items"`
}

type fixtureCase struct {
	Name    string         `json:"name"`
	Request map[string]any `json:"request"`
	Raw     string         `json:"raw"`
	Expect  fixtureExpect  `json:"expect"`
}

func loadFixture(t *testing.T) []fixtureCase {
	t.Helper()
	b, err := os.ReadFile("testdata/contract/conformance.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Version int           `json:"version"`
		Cases   []fixtureCase `json:"cases"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	return f.Cases
}

// wire returns the message bytes with a unique id (notifications keep none).
func (c fixtureCase) wire(id int) []byte {
	if c.Raw != "" {
		return []byte(c.Raw)
	}
	m := map[string]any{}
	for k, v := range c.Request {
		m[k] = v
	}
	if _, ok := m["id"]; ok {
		m["id"] = id
	}
	b, _ := json.Marshal(m)
	return b
}

func (c fixtureCase) isNotification() bool {
	_, ok := c.Request["id"]
	return c.Raw == "" && !ok
}

func asMap(v any) map[string]any { m, _ := v.(map[string]any); return m }

// checkOutcome asserts one decoded JSON-RPC response (nil when none arrived).
func checkOutcome(t *testing.T, transport string, c fixtureCase, resp map[string]any) {
	t.Helper()
	e := c.Expect
	fail := func(format string, args ...any) {
		t.Errorf("[%s] %s: %s", transport, c.Name, fmt.Sprintf(format, args...))
	}
	if e.NoResponse {
		if resp != nil {
			fail("expected no response, got %v", resp)
		}
		return
	}
	if resp == nil {
		fail("no response")
		return
	}
	if resp["jsonrpc"] != "2.0" {
		fail("jsonrpc = %v", resp["jsonrpc"])
	}
	rpcErr := asMap(resp["error"])
	if e.ErrorCode != nil {
		if rpcErr == nil || rpcErr["code"] != float64(*e.ErrorCode) {
			fail("error = %v, want code %d", resp["error"], *e.ErrorCode)
		}
		return
	}
	if rpcErr != nil {
		fail("unexpected JSON-RPC error %v", rpcErr)
		return
	}
	result := asMap(resp["result"])
	if result == nil {
		fail("missing result object")
		return
	}
	for _, k := range e.ResultKeys {
		if _, ok := result[k]; !ok {
			fail("result lacks %q", k)
		}
	}
	for k, v := range e.ResultEquals {
		if !reflect.DeepEqual(result[k], v) {
			fail("result.%s = %v, want %v", k, result[k], v)
		}
	}
	if e.IsError == nil {
		return
	}
	if result["isError"] != *e.IsError {
		fail("isError = %v, want %v (%v)", result["isError"], *e.IsError, result["content"])
		return
	}
	content, _ := result["content"].([]any)
	if len(content) == 0 || asMap(content[0])["type"] != "text" || asMap(content[0])["text"] == "" {
		fail("missing text content block")
	}
	sc := asMap(result["structuredContent"])
	if sc == nil {
		fail("structuredContent must be an object")
		return
	}
	if e.ErrorCategory != "" {
		if got := asMap(sc["error"])["category"]; got != e.ErrorCategory {
			fail("error category = %v, want %s", got, e.ErrorCategory)
		}
	}
	for _, k := range e.StructuredNonempty {
		if s, _ := sc[k].(string); strings.TrimSpace(s) == "" {
			fail("structuredContent.%s is empty", k)
		}
	}
	for k, v := range e.StructuredEquals {
		if !reflect.DeepEqual(sc[k], v) {
			fail("structuredContent.%s = %v, want %v", k, sc[k], v)
		}
	}
	for k, n := range e.MinItems {
		if arr, _ := sc[k].([]any); len(arr) < n {
			fail("structuredContent.%s has %d items, want >= %d", k, len(arr), n)
		}
	}
}

func decodeJSON(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("decode %q: %v", b, err)
	}
	return m
}

func TestConformanceFixture_DirectDispatch(t *testing.T) {
	srv := NewServer(loadContentIndex(t))
	for i, c := range loadFixture(t) {
		if c.Raw != "" {
			continue // raw bytes only exist on a transport
		}
		var req Request
		if err := json.Unmarshal(c.wire(i+1), &req); err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		resp := srv.HandleRequest(context.Background(), req)
		var got map[string]any
		if resp != nil {
			b, _ := json.Marshal(resp)
			got = decodeJSON(t, b)
		}
		checkOutcome(t, "direct", c, got)
	}
}

func TestConformanceFixture_Stdio(t *testing.T) {
	srv := NewServer(loadContentIndex(t))
	cases := loadFixture(t)
	var in bytes.Buffer
	for i, c := range cases {
		in.Write(c.wire(i + 1))
		in.WriteByte('\n')
	}
	var out bytes.Buffer
	if err := NewStdioTransport(srv, &in, &out).Serve(context.Background()); err != nil {
		t.Fatal(err)
	}
	byID := map[int]map[string]any{}
	var nullID []map[string]any
	sc := bufio.NewScanner(&out)
	sc.Buffer(make([]byte, 1<<20), 8<<20)
	for sc.Scan() {
		m := decodeJSON(t, sc.Bytes())
		if id, ok := m["id"].(float64); ok {
			byID[int(id)] = m
		} else {
			nullID = append(nullID, m)
		}
	}
	for i, c := range cases {
		switch {
		case c.Raw != "":
			var got map[string]any
			if len(nullID) > 0 {
				got, nullID = nullID[0], nullID[1:]
			}
			checkOutcome(t, "stdio", c, got)
		case c.isNotification():
			checkOutcome(t, "stdio", c, nil)
		default:
			checkOutcome(t, "stdio", c, byID[i+1])
		}
	}
	if len(nullID) != 0 {
		t.Errorf("stdio: %d unexpected responses without id", len(nullID))
	}
}

func TestConformanceFixture_HTTPStateless(t *testing.T) {
	tr := NewHTTPTransport(NewServer(loadContentIndex(t)))
	mux := http.NewServeMux()
	tr.Mount(mux, "/mcp")
	ts := httptest.NewServer(mux)
	defer ts.Close()
	for i, c := range loadFixture(t) {
		resp := post(t, ts.URL+"/mcp/message", string(c.wire(i+1)))
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		var got map[string]any
		if resp.StatusCode != http.StatusAccepted {
			got = decodeJSON(t, body)
		}
		checkOutcome(t, "http", c, got)
	}
}

func TestConformanceFixture_HTTPSSE(t *testing.T) {
	tr := NewHTTPTransport(NewServer(loadContentIndex(t)))
	mux := http.NewServeMux()
	tr.Mount(mux, "/mcp")
	ts := httptest.NewServer(mux)
	defer func() { tr.Close(); ts.Close() }()

	c := openSSE(t, ts.URL)
	defer c.close()
	cases := loadFixture(t)
	sync := map[int]map[string]any{}
	pending := 0
	for i, fc := range cases {
		resp := post(t, ts.URL+c.endpoint, string(fc.wire(i+1)))
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		switch {
		case resp.StatusCode != http.StatusAccepted:
			sync[i] = decodeJSON(t, body) // rejected before dispatch (e.g. parse error)
		case !fc.isNotification():
			pending++
		}
	}
	streamed := map[int]map[string]any{}
	lastID := 0
	for pending > 0 {
		ev, err := c.next()
		if err != nil {
			t.Fatalf("SSE stream ended with %d responses pending: %v", pending, err)
		}
		m := decodeJSON(t, []byte(ev.Data))
		id := int(m["id"].(float64))
		if id <= lastID {
			t.Errorf("SSE response %d arrived after %d (out of order)", id, lastID)
		}
		lastID = id
		streamed[id] = m
		pending--
	}
	for i, fc := range cases {
		switch {
		case sync[i] != nil:
			checkOutcome(t, "sse", fc, sync[i])
		case fc.isNotification():
			checkOutcome(t, "sse", fc, nil)
		default:
			checkOutcome(t, "sse", fc, streamed[i+1])
		}
	}
}

// TestConformanceFixture_CoversEveryCapability keeps the fixture complete:
// each advertised tool, resource, and prompt needs a positive and a negative case.
func TestConformanceFixture_CoversEveryCapability(t *testing.T) {
	srv := NewServer(createTestIndexer())
	type cover struct{ pos, neg bool }
	tools, resources, prompts := map[string]*cover{}, map[string]*cover{}, map[string]*cover{}
	for _, n := range ToolNames() {
		tools[n] = &cover{}
	}
	for _, r := range srv.resourceList() {
		resources[r["uri"].(string)] = &cover{}
	}
	for _, p := range promptList() {
		prompts[p["name"].(string)] = &cover{}
	}
	negResource, negPrompt := false, false
	for _, c := range loadFixture(t) {
		params := asMap(c.Request["params"])
		negative := c.Expect.ErrorCode != nil || (c.Expect.IsError != nil && *c.Expect.IsError)
		mark := func(m map[string]*cover, key string) {
			if cv, ok := m[key]; ok {
				if negative {
					cv.neg = true
				} else {
					cv.pos = true
				}
			}
		}
		switch c.Request["method"] {
		case "tools/call":
			name, _ := params["name"].(string)
			mark(tools, name)
		case "resources/read":
			uri, _ := params["uri"].(string)
			mark(resources, uri)
			negResource = negResource || negative
		case "prompts/get":
			name, _ := params["name"].(string)
			mark(prompts, name)
			negPrompt = negPrompt || negative
		}
	}
	for n, cv := range tools {
		if !cv.pos || !cv.neg {
			t.Errorf("tool %s: positive=%v negative=%v", n, cv.pos, cv.neg)
		}
	}
	for n, cv := range resources {
		if !cv.pos {
			t.Errorf("resource %s has no positive case", n)
		}
	}
	for n, cv := range prompts {
		if !cv.pos {
			t.Errorf("prompt %s has no positive case", n)
		}
	}
	if !negResource || !negPrompt {
		t.Error("resources/read and prompts/get need negative cases")
	}
}
