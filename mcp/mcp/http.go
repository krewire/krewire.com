package mcp

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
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
	maxConcurrentSessions int
	sessionBuffer         int
}

// NewHTTPTransport creates an HTTP transport handler for the MCP Server.
func NewHTTPTransport(srv *Server) *HTTPTransport {
	return &HTTPTransport{
		srv:                   srv,
		sessions:              make(map[string]chan *Response),
		maxConcurrentSessions: DefaultMaxConcurrentSessions,
		sessionBuffer:         DefaultSessionBuffer,
	}
}

// Mount attaches MCP routes (/sse, /message, /health) under prefix to the given mux.
func (h *HTTPTransport) Mount(mux *http.ServeMux, prefix string) {
	prefix = stringsTrimSlash(prefix)
	ssePath := prefix + "/sse"
	msgPath := prefix + "/message"
	healthPath := prefix + "/health"
	readyPath := prefix + "/ready"
	rootPath := prefix + "/"

	mux.HandleFunc(ssePath, h.handleSSE)
	mux.HandleFunc(msgPath, h.handleMessage)
	mux.HandleFunc(healthPath, h.handleHealth)
	mux.HandleFunc(readyPath, h.handleReady)
	mux.HandleFunc(prefix, h.handleRoot)
	mux.HandleFunc(rootPath, h.handleRoot)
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
	endpointURI := fmt.Sprintf("/mcp/message?sessionId=%s", sessionID)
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

// handleHealth is the liveness probe: it answers 200 while the process serves
// requests and reports documentation readiness in the body.
func (h *HTTPTransport) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, h.srv.Status())
}

// handleReady is the readiness probe: it answers 200 only when the documentation
// index is fully built, and 503 otherwise. Deployment health checks use it.
func (h *HTTPTransport) handleReady(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "no-store")
	st := h.srv.Status()
	code := http.StatusOK
	if !st.Ready {
		code = http.StatusServiceUnavailable
	}
	writeJSON(w, code, st)
}

func (h *HTTPTransport) handleRoot(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}

	if r.Method == http.MethodPost {
		h.handleMessage(w, r)
		return
	}

	w.Header().Set("Content-Type", "application/json")

	info := map[string]any{
		"server":           "krewire",
		"description":      "Krewire Model Context Protocol (MCP) Server",
		"protocol_version": ProtocolVersion,
		"version":          ServerVersion,
		"endpoints": map[string]string{
			"sse":     "/mcp/sse",
			"message": "/mcp/message",
			"health":  "/mcp/health",
			"ready":   "/mcp/ready",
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
