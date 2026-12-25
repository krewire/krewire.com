package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	agenciesMaxBodyBytes = 64 << 10 // 64 KiB
	agenciesRateLimit    = 10
	agenciesRateWindow   = time.Minute
)

// agenciesRelayConfig configures server-side forwarding from public /agencies
// forms to krewire-dash-api without exposing KREWIRE_API_KEY to browsers.
type agenciesRelayConfig struct {
	dashAPIURL string
	apiKey     string
	client     *http.Client
	rateLimit  int
	rateWindow time.Duration
}

type agenciesRelay struct {
	cfg     agenciesRelayConfig
	mu      sync.Mutex
	buckets map[string]*rateBucket
}

type rateBucket struct {
	count int
	reset time.Time
}

func newAgenciesRelay(cfg agenciesRelayConfig) *agenciesRelay {
	cfg.dashAPIURL = strings.TrimRight(strings.TrimSpace(cfg.dashAPIURL), "/")
	cfg.apiKey = strings.TrimSpace(cfg.apiKey)
	if cfg.client == nil {
		cfg.client = &http.Client{Timeout: 10 * time.Second}
	}
	if cfg.rateLimit <= 0 {
		cfg.rateLimit = agenciesRateLimit
	}
	if cfg.rateWindow <= 0 {
		cfg.rateWindow = agenciesRateWindow
	}
	return &agenciesRelay{
		cfg:     cfg,
		buckets: make(map[string]*rateBucket),
	}
}

func (ar *agenciesRelay) Mount(mux *http.ServeMux) {
	mux.HandleFunc("/api/agencies/requests", ar.handleServiceRequest)
	mux.HandleFunc("/api/agencies/partners/apply", ar.handlePartnerApply)
}

func (ar *agenciesRelay) handleServiceRequest(w http.ResponseWriter, r *http.Request) {
	ar.handleForward(w, r, "/agencies/requests", sanitizeServiceRequest)
}

func (ar *agenciesRelay) handlePartnerApply(w http.ResponseWriter, r *http.Request) {
	ar.handleForward(w, r, "/agencies/partners/apply", sanitizePartnerApply)
}

type payloadSanitizer func(body []byte) ([]byte, string)

func (ar *agenciesRelay) handleForward(w http.ResponseWriter, r *http.Request, upstreamPath string, sanitize payloadSanitizer) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")

	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeRelayJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}

	if ar.cfg.dashAPIURL == "" || ar.cfg.apiKey == "" {
		writeRelayJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "agency submission service is not configured"})
		return
	}

	if !ar.allowIP(clientIP(r)) {
		writeRelayJSON(w, http.StatusTooManyRequests, map[string]string{"error": "too many submissions, please try again shortly"})
		return
	}

	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if ct != "" && !strings.Contains(ct, "application/json") {
		writeRelayJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "content type must be application/json"})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, agenciesMaxBodyBytes)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeRelayJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "request body too large"})
			return
		}
		writeRelayJSON(w, http.StatusBadRequest, map[string]string{"error": "failed to read request body"})
		return
	}

	clean, errMsg := sanitize(raw)
	if errMsg != "" {
		writeRelayJSON(w, http.StatusBadRequest, map[string]string{"error": errMsg})
		return
	}

	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, ar.cfg.dashAPIURL+upstreamPath, bytes.NewReader(clean))
	if err != nil {
		writeRelayJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to build upstream request"})
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-API-Key", ar.cfg.apiKey)

	resp, err := ar.cfg.client.Do(req)
	if err != nil {
		writeRelayJSON(w, http.StatusBadGateway, map[string]string{"error": "unable to reach agency service"})
		return
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, agenciesMaxBodyBytes))
	if err != nil {
		writeRelayJSON(w, http.StatusBadGateway, map[string]string{"error": "invalid response from agency service"})
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(resp.StatusCode)
	if len(respBody) == 0 {
		return
	}
	if json.Valid(respBody) {
		_, _ = w.Write(respBody)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"message": http.StatusText(resp.StatusCode)})
}

func sanitizeServiceRequest(raw []byte) ([]byte, string) {
	var in struct {
		Name              string `json:"name"`
		Email             string `json:"email"`
		Company           string `json:"company"`
		ServiceType       string `json:"service_type"`
		Budget            string `json:"budget"`
		Timeline          string `json:"timeline"`
		PartnerPreference string `json:"partner_preference"`
		ProjectBrief      string `json:"project_brief"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, "invalid JSON payload"
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Email = strings.TrimSpace(in.Email)
	in.Company = strings.TrimSpace(in.Company)
	in.ServiceType = strings.TrimSpace(in.ServiceType)
	in.Budget = strings.TrimSpace(in.Budget)
	in.Timeline = strings.TrimSpace(in.Timeline)
	in.PartnerPreference = strings.TrimSpace(in.PartnerPreference)
	in.ProjectBrief = strings.TrimSpace(in.ProjectBrief)
	if in.Name == "" || in.Email == "" || in.ProjectBrief == "" {
		return nil, "name, email, and project_brief are required"
	}
	if !strings.Contains(in.Email, "@") {
		return nil, "a valid email address is required"
	}
	b, _ := json.Marshal(in)
	return b, ""
}

func sanitizePartnerApply(raw []byte) ([]byte, string) {
	var in struct {
		Name         string `json:"name"`
		ContactEmail string `json:"contact_email"`
		WebsiteURL   string `json:"website_url"`
		Location     string `json:"location"`
		Tagline      string `json:"tagline"`
		Specialties  string `json:"specialties"`
		Highlights   string `json:"highlights"`
		Description  string `json:"description"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, "invalid JSON payload"
	}
	in.Name = strings.TrimSpace(in.Name)
	in.ContactEmail = strings.TrimSpace(in.ContactEmail)
	in.WebsiteURL = strings.TrimSpace(in.WebsiteURL)
	in.Location = strings.TrimSpace(in.Location)
	in.Tagline = strings.TrimSpace(in.Tagline)
	in.Specialties = strings.TrimSpace(in.Specialties)
	in.Highlights = strings.TrimSpace(in.Highlights)
	in.Description = strings.TrimSpace(in.Description)
	if in.Name == "" || in.ContactEmail == "" || in.WebsiteURL == "" {
		return nil, "name, contact_email, and website_url are required"
	}
	if !strings.Contains(in.ContactEmail, "@") {
		return nil, "a valid contact_email address is required"
	}
	if in.Tagline == "" && in.Description == "" {
		return nil, "tagline or description is required"
	}
	b, _ := json.Marshal(in)
	return b, ""
}

func (ar *agenciesRelay) allowIP(ip string) bool {
	now := time.Now()
	ar.mu.Lock()
	defer ar.mu.Unlock()
	if len(ar.buckets) > 1024 {
		for k, b := range ar.buckets {
			if now.After(b.reset) {
				delete(ar.buckets, k)
			}
		}
	}
	b, ok := ar.buckets[ip]
	if !ok || now.After(b.reset) {
		ar.buckets[ip] = &rateBucket{count: 1, reset: now.Add(ar.cfg.rateWindow)}
		return true
	}
	if b.count >= ar.cfg.rateLimit {
		return false
	}
	b.count++
	return true
}

func clientIP(r *http.Request) string {
	if realIP := strings.TrimSpace(r.Header.Get("X-Real-IP")); realIP != "" {
		return realIP
	}
	if fwd := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); fwd != "" {
		if first, _, ok := strings.Cut(fwd, ","); ok {
			return strings.TrimSpace(first)
		}
		return fwd
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func writeRelayJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
