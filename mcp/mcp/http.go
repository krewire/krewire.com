package mcp

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Default transport capacity limits.
const (
	DefaultMaxConcurrentSessions = 100
	DefaultSessionBuffer         = 64
	MaxRequestBodySize           = 1 << 20 // 1 MiB
	EnqueueTimeout               = 2 * time.Second
	DefaultSessionIdleTimeout    = 30 * time.Minute
	DefaultKeepAlive             = 15 * time.Second
)

// Transport-level JSON-RPC error codes (implementation-defined server error range).
const (
	CodeSessionNotFound  = -32011
	CodeQueueSaturated   = -32012
	CodeSessionClosed    = -32013
	retryAfterSaturation = 1 // seconds
)

// HTTPLimits bounds the resources used by the HTTP/SSE transport.
type HTTPLimits struct {
	// MaxSessions is the maximum number of concurrently open SSE sessions.
	MaxSessions int
	// SessionQueue is the number of responses that may wait for an SSE writer.
	SessionQueue int
	// EnqueueTimeout is how long a POST waits for queue space before answering
	// 503 with Retry-After. The request is never acknowledged with 202 unless
	// its response was enqueued.
	EnqueueTimeout time.Duration
	// SessionIdleTimeout closes SSE sessions without traffic for this long (0 disables).
	SessionIdleTimeout time.Duration
	// KeepAlive is the SSE comment-ping interval; it also paces idle checks.
	KeepAlive time.Duration
	// MaxBodyBytes is the maximum JSON-RPC request body; larger bodies get 413.
	MaxBodyBytes int64
}

// DefaultHTTPLimits returns the production transport limits.
func DefaultHTTPLimits() HTTPLimits {
	return HTTPLimits{
		MaxSessions:        DefaultMaxConcurrentSessions,
		SessionQueue:       DefaultSessionBuffer,
		EnqueueTimeout:     EnqueueTimeout,
		SessionIdleTimeout: DefaultSessionIdleTimeout,
		KeepAlive:          DefaultKeepAlive,
		MaxBodyBytes:       MaxRequestBodySize,
	}
}

func (l HTTPLimits) withDefaults() HTTPLimits {
	d := DefaultHTTPLimits()
	if l.MaxSessions <= 0 {
		l.MaxSessions = d.MaxSessions
	}
	if l.SessionQueue <= 0 {
		l.SessionQueue = d.SessionQueue
	}
	if l.EnqueueTimeout <= 0 {
		l.EnqueueTimeout = d.EnqueueTimeout
	}
	if l.SessionIdleTimeout < 0 {
		l.SessionIdleTimeout = 0
	}
	if l.KeepAlive <= 0 {
		l.KeepAlive = d.KeepAlive
	}
	if l.MaxBodyBytes <= 0 {
		l.MaxBodyBytes = d.MaxBodyBytes
	}
	return l
}

// TransportMetrics holds low-cardinality transport counters.
type TransportMetrics struct {
	ActiveSessions   int64 `json:"active_sessions"`
	SessionsOpened   int64 `json:"sessions_opened"`
	SessionsRejected int64 `json:"sessions_rejected"`
	Disconnects      int64 `json:"disconnects"`
	IdleTimeouts     int64 `json:"idle_timeouts"`
	ShutdownCloses   int64 `json:"shutdown_closes"`
	QueueSaturated   int64 `json:"queue_saturated"`
	RequestsRejected int64 `json:"requests_rejected"`
}

type transportCounters struct {
	opened, rejected, disconnects, idle, shutdown, saturated, badRequests atomic.Int64
}

// session is one SSE stream. Its queue is never closed: writers select on done,
// so a POST racing a disconnect can never send on a closed channel.
type session struct {
	id       string
	queue    chan *Response
	done     chan struct{}
	once     sync.Once
	lastSeen atomic.Int64 // unix nanoseconds
}

func (s *session) touch()  { s.lastSeen.Store(time.Now().UnixNano()) }
func (s *session) finish() { s.once.Do(func() { close(s.done) }) }

// HTTPTransport coordinates SSE and HTTP message endpoints for the public MCP server.
type HTTPTransport struct {
	srv       *Server
	limits    HTTPLimits
	mu        sync.Mutex
	sessions  map[string]*session
	prefix    string
	closing   chan struct{}
	closeOnce sync.Once
	counters  transportCounters
}

// NewHTTPTransport creates an HTTP transport with DefaultHTTPLimits.
func NewHTTPTransport(srv *Server) *HTTPTransport {
	return NewHTTPTransportWithLimits(srv, DefaultHTTPLimits())
}

// NewHTTPTransportWithLimits creates an HTTP transport with explicit limits.
// Zero values fall back to the defaults.
func NewHTTPTransportWithLimits(srv *Server, limits HTTPLimits) *HTTPTransport {
	return &HTTPTransport{
		srv:      srv,
		limits:   limits.withDefaults(),
		sessions: make(map[string]*session),
		prefix:   "/mcp",
		closing:  make(chan struct{}),
	}
}

// Mount attaches the unified MCP endpoint and its backward-compatible aliases
// under prefix to the given mux.
func (h *HTTPTransport) Mount(mux *http.ServeMux, prefix string) {
	prefix = strings.TrimRight(prefix, "/")
	if prefix == "" {
		prefix = "/mcp"
	}
	h.mu.Lock()
	h.prefix = prefix
	h.mu.Unlock()

	mux.HandleFunc(prefix, h.handleRoot)
	mux.HandleFunc(prefix+"/", h.handleRoot)
	mux.HandleFunc(prefix+"/sse", h.handleSSE)
	mux.HandleFunc(prefix+"/message", h.handleMessage)
	mux.HandleFunc(prefix+"/health", h.handleHealth)
	mux.HandleFunc(prefix+"/ready", h.handleReady)

	if sec := h.srv.security; sec != nil {
		if sec.OIDCSSO != nil {
			mux.HandleFunc(prefix+"/sso/oidc/login", sec.OIDCSSO.HandleLogin)
			mux.HandleFunc(prefix+"/sso/oidc/callback", sec.OIDCSSO.HandleCallback)
		}
		if sec.SAMLSSO != nil {
			mux.HandleFunc(prefix+"/sso/saml/metadata", sec.SAMLSSO.HandleMetadata)
			mux.HandleFunc(prefix+"/sso/saml/acs", sec.SAMLSSO.HandleACS)
		}
	}
}

func (h *HTTPTransport) prefixPath() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.prefix == "" {
		return "/mcp"
	}
	return h.prefix
}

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

// Close ends every open SSE session and rejects new ones. It is safe to call
// more than once and is intended for http.Server.RegisterOnShutdown.
func (h *HTTPTransport) Close() {
	h.closeOnce.Do(func() { close(h.closing) })
}

// ActiveSessions returns the current count of active SSE sessions.
func (h *HTTPTransport) ActiveSessions() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.sessions)
}

// Metrics returns a snapshot of the transport counters.
func (h *HTTPTransport) Metrics() TransportMetrics {
	return TransportMetrics{
		ActiveSessions:   int64(h.ActiveSessions()),
		SessionsOpened:   h.counters.opened.Load(),
		SessionsRejected: h.counters.rejected.Load(),
		Disconnects:      h.counters.disconnects.Load(),
		IdleTimeouts:     h.counters.idle.Load(),
		ShutdownCloses:   h.counters.shutdown.Load(),
		QueueSaturated:   h.counters.saturated.Load(),
		RequestsRejected: h.counters.badRequests.Load(),
	}
}

var (
	errTransportClosed = errors.New("server is shutting down")
	errTooManySessions = errors.New("maximum concurrent sessions reached")
)

func (h *HTTPTransport) registerSession() (*session, error) {
	select {
	case <-h.closing:
		return nil, errTransportClosed
	default:
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.sessions) >= h.limits.MaxSessions {
		return nil, errTooManySessions
	}
	s := &session{
		id:    generateSessionID(),
		queue: make(chan *Response, h.limits.SessionQueue),
		done:  make(chan struct{}),
	}
	s.touch()
	h.sessions[s.id] = s
	return s, nil
}

func (h *HTTPTransport) unregisterSession(s *session) {
	s.finish()
	h.mu.Lock()
	delete(h.sessions, s.id)
	h.mu.Unlock()
}

func (h *HTTPTransport) lookupSession(id string) (*session, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, ok := h.sessions[id]
	return s, ok
}

func setCORS(w http.ResponseWriter, methods string) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", methods)
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-API-Key")
}

func (h *HTTPTransport) methodNotAllowed(w http.ResponseWriter, allow string) {
	h.counters.badRequests.Add(1)
	w.Header().Set("Allow", allow)
	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
}

func acceptsEventStream(r *http.Request) bool {
	accept := r.Header.Get("Accept")
	if accept == "" {
		return true
	}
	for _, part := range strings.Split(accept, ",") {
		mt, _, err := mime.ParseMediaType(strings.TrimSpace(part))
		if err == nil && (mt == "text/event-stream" || mt == "*/*" || mt == "text/*") {
			return true
		}
	}
	return false
}

func (h *HTTPTransport) handleSSE(w http.ResponseWriter, r *http.Request) {
	setCORS(w, "GET, OPTIONS")
	switch r.Method {
	case http.MethodOptions:
		w.WriteHeader(http.StatusNoContent)
		return
	case http.MethodGet:
	default:
		h.methodNotAllowed(w, "GET, OPTIONS")
		return
	}
	if !acceptsEventStream(r) {
		h.counters.badRequests.Add(1)
		http.Error(w, "not acceptable: SSE endpoint produces text/event-stream", http.StatusNotAcceptable)
		return
	}
	if sec := h.srv.security; sec != nil {
		ctx, _, code, err := sec.authenticateRequest(r)
		if err != nil {
			http.Error(w, "unauthorized: "+err.Error(), code)
			return
		}
		r = r.WithContext(ctx)
	}
	h.serveSSE(w, r, h.prefixPath()+"/message")
}

func (h *HTTPTransport) serveSSE(w http.ResponseWriter, r *http.Request, endpointBase string) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	s, err := h.registerSession()
	if err != nil {
		h.counters.rejected.Add(1)
		w.Header().Set("Retry-After", "5")
		http.Error(w, "server overloaded: "+err.Error(), http.StatusServiceUnavailable)
		return
	}
	h.counters.opened.Add(1)
	defer h.unregisterSession(s)

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	if _, err := fmt.Fprintf(w, "event: endpoint\ndata: %s?sessionId=%s\n\n", endpointBase, s.id); err != nil {
		h.counters.disconnects.Add(1)
		return
	}
	flusher.Flush()

	ticker := time.NewTicker(h.limits.KeepAlive)
	defer ticker.Stop()
	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			h.counters.disconnects.Add(1)
			return
		case <-h.closing:
			h.counters.shutdown.Add(1)
			return
		case <-ticker.C:
			if idle := h.limits.SessionIdleTimeout; idle > 0 && time.Since(time.Unix(0, s.lastSeen.Load())) > idle {
				h.counters.idle.Add(1)
				return
			}
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				h.counters.disconnects.Add(1)
				return
			}
			flusher.Flush()
		case resp := <-s.queue:
			b, err := json.Marshal(resp)
			if err != nil {
				b, _ = json.Marshal(&Response{JSONRPC: "2.0", ID: resp.ID, Error: &Error{Code: CodeInternalError, Message: "failed to encode response"}})
			}
			if _, err := fmt.Fprintf(w, "event: message\ndata: %s\n\n", b); err != nil {
				h.counters.disconnects.Add(1)
				return
			}
			flusher.Flush()
			s.touch()
		}
	}
}

// writeRPCError answers with an HTTP status and a JSON-RPC error body.
func writeRPCError(w http.ResponseWriter, status int, id any, code int, msg string) {
	writeJSON(w, status, &Response{JSONRPC: "2.0", ID: id, Error: &Error{Code: code, Message: msg}})
}

func (h *HTTPTransport) handleMessage(w http.ResponseWriter, r *http.Request) {
	setCORS(w, "POST, OPTIONS")
	switch r.Method {
	case http.MethodOptions:
		w.WriteHeader(http.StatusNoContent)
		return
	case http.MethodPost:
	default:
		h.methodNotAllowed(w, "POST, OPTIONS")
		return
	}
	if ct := r.Header.Get("Content-Type"); ct != "" {
		if mt, _, err := mime.ParseMediaType(ct); err != nil || mt != "application/json" {
			h.counters.badRequests.Add(1)
			writeRPCError(w, http.StatusUnsupportedMediaType, nil, CodeInvalidRequest, "unsupported media type: use Content-Type: application/json")
			return
		}
	}

	// Resolve the session before doing any work so unknown sessions fail fast.
	var s *session
	if id := r.URL.Query().Get("sessionId"); id != "" {
		var ok bool
		if s, ok = h.lookupSession(id); !ok {
			h.counters.badRequests.Add(1)
			writeRPCError(w, http.StatusNotFound, nil, CodeSessionNotFound, "unknown or expired sessionId: open a new SSE stream at /mcp/sse")
			return
		}
	}

	r.Body = http.MaxBytesReader(w, r.Body, h.limits.MaxBodyBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		h.counters.badRequests.Add(1)
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeRPCError(w, http.StatusRequestEntityTooLarge, nil, CodeInvalidRequest,
				fmt.Sprintf("payload too large: request body exceeds %d bytes", h.limits.MaxBodyBytes))
			return
		}
		writeRPCError(w, http.StatusBadRequest, nil, CodeParseError, "failed to read request body")
		return
	}

	ctx := r.Context()
	if sec := h.srv.security; sec != nil {
		var code int
		var err error
		ctx, _, code, err = sec.authenticateRequest(r)
		if err != nil {
			writeRPCError(w, code, nil, CodeUnauthenticated, err.Error())
			return
		}
	}

	var req Request
	if err := json.Unmarshal(body, &req); err != nil {
		h.counters.badRequests.Add(1)
		writeRPCError(w, http.StatusBadRequest, nil, CodeParseError, "parse error: invalid JSON")
		return
	}

	resp := h.srv.HandleRequest(ctx, req)

	if s == nil {
		// Stateless JSON-RPC: the response is the HTTP body.
		if resp == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		status := http.StatusOK
		if resp.Error != nil {
			switch resp.Error.Code {
			case CodeUnauthenticated:
				status = http.StatusUnauthorized
			case CodeTierRequired:
				status = http.StatusPaymentRequired
			case CodeForbidden:
				status = http.StatusForbidden
			case CodeRateLimited:
				status = http.StatusTooManyRequests
				if data, ok := resp.Error.Data.(map[string]any); ok {
					if secVal, ok := data["retry_after_seconds"].(int); ok && secVal > 0 {
						w.Header().Set("Retry-After", strconv.Itoa(secVal))
					}
				}
			}
		}
		writeJSON(w, status, resp)
		return
	}

	s.touch()
	if resp == nil { // notification: nothing to deliver
		w.WriteHeader(http.StatusAccepted)
		return
	}
	timer := time.NewTimer(h.limits.EnqueueTimeout)
	defer timer.Stop()
	select {
	case s.queue <- resp:
		w.WriteHeader(http.StatusAccepted)
	case <-s.done:
		writeRPCError(w, http.StatusGone, req.ID, CodeSessionClosed, "session closed before the response could be delivered: reconnect and retry")
	case <-timer.C:
		h.counters.saturated.Add(1)
		w.Header().Set("Retry-After", strconv.Itoa(retryAfterSaturation))
		writeRPCError(w, http.StatusServiceUnavailable, req.ID, CodeQueueSaturated, "session response queue is saturated: retry after the client drains the SSE stream")
	case <-ctx.Done():
		// The client abandoned the POST; nothing was enqueued and nothing can be written.
	}
}

// healthBody is the JSON body of /mcp/health and /mcp/ready.
type healthBody struct {
	ServerStatus
	Sessions TransportMetrics `json:"sessions"`
}

// handleHealth is the liveness probe: it answers 200 while the process serves
// requests and reports documentation readiness in the body.
func (h *HTTPTransport) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		h.methodNotAllowed(w, "GET, HEAD")
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, healthBody{ServerStatus: h.srv.Status(), Sessions: h.Metrics()})
}

// handleReady is the readiness probe: it answers 200 only when the documentation
// index is fully built, and 503 otherwise. Deployment health checks use it.
func (h *HTTPTransport) handleReady(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		h.methodNotAllowed(w, "GET, HEAD")
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "no-store")
	st := h.srv.Status()
	code := http.StatusOK
	if !st.Ready {
		code = http.StatusServiceUnavailable
	}
	writeJSON(w, code, healthBody{ServerStatus: st, Sessions: h.Metrics()})
}

// handleRoot serves the unified MCP endpoint. One URL handles every
// interaction: POST for JSON-RPC messages, GET with "Accept: text/event-stream"
// for the SSE stream, OPTIONS for CORS preflight, and any other GET returns
// endpoint metadata.
func (h *HTTPTransport) handleRoot(w http.ResponseWriter, r *http.Request) {
	setCORS(w, "GET, POST, OPTIONS")
	switch r.Method {
	case http.MethodOptions:
		w.WriteHeader(http.StatusOK)
		return
	case http.MethodPost:
		base := h.prefixPath()
		if strings.TrimRight(r.URL.Path, "/") != base {
			http.NotFound(w, r)
			return
		}
		h.handleMessage(w, r)
		return
	case http.MethodGet, http.MethodHead:
		base := h.prefixPath()
		if strings.TrimRight(r.URL.Path, "/") != base {
			http.NotFound(w, r)
			return
		}
		if wantsEventStream(r) {
			if sec := h.srv.security; sec != nil {
				ctx, _, code, err := sec.authenticateRequest(r)
				if err != nil {
					http.Error(w, "unauthorized: "+err.Error(), code)
					return
				}
				r = r.WithContext(ctx)
			}
			h.serveSSE(w, r, base)
			return
		}
	default:
		h.methodNotAllowed(w, "GET, HEAD, POST, OPTIONS")
		return
	}
	base := h.prefixPath()
	writeJSON(w, http.StatusOK, map[string]any{
		"server":           "krewire",
		"description":      "Krewire Model Context Protocol (MCP) Server",
		"protocol_version": ProtocolVersion,
		"version":          ServerVersion,
		"endpoint":         base,
		"transports": map[string]string{
			"http": "POST " + base,
			"sse":  "GET " + base + " with Accept: text/event-stream",
		},
		"endpoints": map[string]string{
			"mcp":            base,
			"health":         base + "/health",
			"ready":          base + "/ready",
			"legacy_sse":     base + "/sse",
			"legacy_message": base + "/message",
		},
		"documentation": "https://krewire.com/docs/getting-started/mcp-server",
		"repository":    "https://github.com/krewire/krewire.com",
	})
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
