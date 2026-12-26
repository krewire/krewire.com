package main

import (
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	siteConfigMaxBytes = 128 << 10 // 128 KiB
	siteConfigCacheTTL = 15 * time.Second
)

type siteConfigRelay struct {
	dashAPIURL string
	apiKey     string
	client     *http.Client
	ttl        time.Duration

	mu        sync.RWMutex
	cached    []byte
	expiresAt time.Time
}

func newSiteConfigRelay(dashAPIURL, apiKey string) *siteConfigRelay {
	return &siteConfigRelay{
		dashAPIURL: strings.TrimRight(strings.TrimSpace(dashAPIURL), "/"),
		apiKey:     strings.TrimSpace(apiKey),
		client:     &http.Client{Timeout: 5 * time.Second},
		ttl:        siteConfigCacheTTL,
	}
}

func (sr *siteConfigRelay) Mount(mux *http.ServeMux) {
	mux.HandleFunc("/api/site/config", sr.handleGet)
}

func (sr *siteConfigRelay) handleGet(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeRelayJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if sr.dashAPIURL == "" || sr.apiKey == "" {
		writeRelayJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "site config service is not configured"})
		return
	}

	now := time.Now()
	sr.mu.RLock()
	if len(sr.cached) > 0 && now.Before(sr.expiresAt) {
		body := append([]byte(nil), sr.cached...)
		sr.mu.RUnlock()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=30")
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(body)
		}
		return
	}
	sr.mu.RUnlock()

	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, sr.dashAPIURL+"/api/site/config", nil)
	if err != nil {
		writeRelayJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to build upstream request"})
		return
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-API-Key", sr.apiKey)

	resp, err := sr.client.Do(req)
	if err != nil {
		sr.serveStaleOrError(w, r, http.StatusBadGateway, "unable to reach site config service")
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		sr.serveStaleOrError(w, r, resp.StatusCode, "site config unavailable")
		return
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, siteConfigMaxBytes))
	if err != nil || len(body) == 0 {
		sr.serveStaleOrError(w, r, http.StatusBadGateway, "invalid site config response")
		return
	}

	sr.mu.Lock()
	sr.cached = body
	sr.expiresAt = now.Add(sr.ttl)
	sr.mu.Unlock()

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=30")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
}

func (sr *siteConfigRelay) serveStaleOrError(w http.ResponseWriter, r *http.Request, code int, msg string) {
	sr.mu.RLock()
	stale := append([]byte(nil), sr.cached...)
	sr.mu.RUnlock()
	if len(stale) > 0 {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=15")
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(stale)
		}
		return
	}
	writeRelayJSON(w, code, map[string]string{"error": msg})
}
