package mcp

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Default transport capacity limits
const (
	DefaultMaxConcurrentSessions = 100
	DefaultSessionBuffer         = 64
	MaxRequestBodySize           = 1 << 20 // 1 MB
	EnqueueTimeout               = 2 * time.Second
)

// HTTPTransport coordinates SSE and HTTP message endpoints for the public MCP server.
type HTTPTransport struct {
	srv                   *Server
	mu                    sync.RWMutex
	sessions              map[string]chan *Response
	prefix                string
	maxConcurrentSessions int
	sessionBuffer         int
}

// NewHTTPTransport creates an HTTP transport handler for the MCP Server.
func NewHTTPTransport(srv *Server) *HTTPTransport {
	return &HTTPTransport{
		srv:                   srv,
		sessions:              make(map[string]chan *Response),
		prefix:                "/mcp",
		maxConcurrentSessions: DefaultMaxConcurrentSessions,
		sessionBuffer:         DefaultSessionBuffer,
	}
}

// Mount attaches the unified MCP endpoint and its backward-compatible aliases
// under prefix to the given mux.
//
// The canonical entry point is prefix itself: POST carries JSON-RPC messages,
// GET with "Accept: text/event-stream" opens the SSE stream, and GET without
// that header returns endpoint metadata. The legacy /sse and /message routes
// stay mounted so existing clients keep working against one shared endpoint.
func (h *HTTPTransport) Mount(mux *http.ServeMux, prefix string) {
	prefix = stringsTrimSlash(prefix)
	if prefix == "" {
		prefix = "/mcp"
	}

	h.mu.Lock()
	h.prefix = prefix
	h.mu.Unlock()

	ssePath := prefix + "/sse"
	msgPath := prefix + "/message"
	healthPath := prefix + "/health"
	rootPath := prefix + "/"

	mux.HandleFunc(prefix, h.handleRoot)
	mux.HandleFunc(rootPath, h.handleRoot)
	mux.HandleFunc(ssePath, h.handleSSE)
	mux.HandleFunc(msgPath, h.handleMessage)
	mux.HandleFunc(healthPath, h.handleHealth)
}

// prefixPath returns the mounted base path of the unified MCP endpoint.
func (h *HTTPTransport) prefixPath() string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.prefix == "" {
		return "/mcp"
	}
	return h.prefix
}

// wantsEventStream reports whether the client asked for an SSE stream, either
// through the standard Accept header or an explicit stream query parameter.
func wantsEventStream(r *http.Request) bool {
	switch strings.ToLower(strings.TrimSpace(r.URL.Query().Get("stream"))) {
	case "1", "true", "sse":
		return true
	}
	for _, part := range strings.Split(r.Header.Get("Accept"), ",") {
		if strings.Contains(strings.ToLower(part), "text/event-stream") {
			return true
		}
	}
	return false
}

func stringsTrimSlash(s string) string {
	for len(s) > 0 && s[len(s)-1] == '/' {
		s = s[:len(s)-1]
	}
	return s
}

func (h *HTTPTransport) registerSession(id string) (chan *Response, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if len(h.sessions) >= h.maxConcurrentSessions {
		return nil, fmt.Errorf("server overloaded: maximum concurrent sessions reached (%d)", h.maxConcurrentSessions)
	}

	ch := make(chan *Response, h.sessionBuffer)
	h.sessions[id] = ch
	return ch, nil
}

func (h *HTTPTransport) unregisterSession(id string) {
	h.mu.Lock()
	if ch, ok := h.sessions[id]; ok {
		close(ch)
		delete(h.sessions, id)
	}
	h.mu.Unlock()
}

func (h *HTTPTransport) getSession(id string) (chan *Response, bool) {
	h.mu.RLock()
	ch, ok := h.sessions[id]
	h.mu.RUnlock()
	return ch, ok
}

// ActiveSessions returns the current count of active SSE sessions.
func (h *HTTPTransport) ActiveSessions() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.sessions)
}

func (h *HTTPTransport) handleSSE(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}

	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed: SSE requires GET", http.StatusMethodNotAllowed)
		return
	}

	h.serveSSE(w, r, h.prefixPath()+"/message")
}

// serveSSE streams JSON-RPC responses as Server-Sent Events. Clients post their
// requests back to endpointBase with the sessionId query parameter attached.
func (h *HTTPTransport) serveSSE(w http.ResponseWriter, r *http.Request, endpointBase string) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	sessionID := generateSessionID()
	respCh, err := h.registerSession(sessionID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	defer h.unregisterSession(sessionID)

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	// Send endpoint event for MCP clients
	endpointURI := fmt.Sprintf("%s?sessionId=%s", endpointBase, sessionID)
	fmt.Fprintf(w, "event: endpoint\ndata: %s\n\n", endpointURI)
	flusher.Flush()

	ctx := r.Context()
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			// SSE keepalive ping
			fmt.Fprintf(w, ": ping\n\n")
			flusher.Flush()
		case resp, ok := <-respCh:
			if !ok {
				return
			}
			b, err := json.Marshal(resp)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "event: message\ndata: %s\n\n", string(b))
			flusher.Flush()
		}
	}
}

func (h *HTTPTransport) handleMessage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}

	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed: message endpoint requires POST", http.StatusMethodNotAllowed)
		return
	}

	// Bounded request body reader with HTTP 413 rejection
	r.Body = http.MaxBytesReader(w, r.Body, MaxRequestBodySize)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			http.Error(w, "payload too large: request body exceeds 1 MB limit", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "bad request: failed to read payload", http.StatusBadRequest)
		return
	}

	var req Request
	if err := json.Unmarshal(body, &req); err != nil {
		resp := &Response{
			JSONRPC: "2.0",
			Error:   &Error{Code: CodeParseError, Message: "parse error: invalid JSON"},
		}
		writeJSON(w, http.StatusBadRequest, resp)
		return
	}

	sessionID := r.URL.Query().Get("sessionId")
	ctx := r.Context()
	resp := h.srv.HandleRequest(ctx, req)

	// If session channel exists, dispatch through SSE with reliable backpressure
	if sessionID != "" {
		if ch, ok := h.getSession(sessionID); ok {
			if resp != nil {
				select {
				case ch <- resp:
					w.WriteHeader(http.StatusAccepted)
					return
				case <-time.After(EnqueueTimeout):
					http.Error(w, "server overloaded: response queue saturated", http.StatusTooManyRequests)
					return
				case <-ctx.Done():
					http.Error(w, "request cancelled by client", http.StatusRequestTimeout)
					return
				}
			}
			w.WriteHeader(http.StatusAccepted)
			return
		}
	}

	// Stateless JSON-RPC fallback: return response directly in HTTP response
	if resp != nil {
		writeJSON(w, http.StatusOK, resp)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPTransport) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Content-Type", "application/json")

	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	status := h.srv.Status()
	_ = json.NewEncoder(w).Encode(status)
}

// handleRoot serves the unified MCP endpoint. One URL handles every
// interaction: POST for JSON-RPC messages, GET with "Accept: text/event-stream"
// for the SSE stream, OPTIONS for CORS preflight, and any other GET returns
// endpoint metadata.
func (h *HTTPTransport) handleRoot(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}

	base := h.prefixPath()
	if stringsTrimSlash(r.URL.Path) != base {
		http.NotFound(w, r)
		return
	}

	if r.Method == http.MethodPost {
		h.handleMessage(w, r)
		return
	}

	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, POST, OPTIONS")
		http.Error(w, "method not allowed: unified MCP endpoint accepts GET, POST, and OPTIONS", http.StatusMethodNotAllowed)
		return
	}

	if wantsEventStream(r) {
		h.serveSSE(w, r, base)
		return
	}

	w.Header().Set("Content-Type", "application/json")

	info := map[string]any{
		"server":           "krewire",
		"description":      "Krewire Model Context Protocol (MCP) Server",
		"protocol_version": ProtocolVersion,
		"version":          "0.2.4",
		"endpoint":         base,
		"transports": map[string]string{
			"http": "POST " + base,
			"sse":  "GET " + base + " with Accept: text/event-stream",
		},
		"endpoints": map[string]string{
			"mcp":            base,
			"health":         base + "/health",
			"legacy_sse":     base + "/sse",
			"legacy_message": base + "/message",
		},
		"documentation": "https://krewire.com/docs/getting-started/mcp-server",
		"repository":    "https://github.com/krewire/krewire.com",
	}
	_ = json.NewEncoder(w).Encode(info)
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func generateSessionID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
