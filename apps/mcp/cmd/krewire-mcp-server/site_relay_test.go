package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSiteConfigRelayCachesAndGuardsMethod(t *testing.T) {
	var hits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "secret-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"hero":{"title_prefix":"Hello."}}`))
	}))
	defer upstream.Close()

	mux := http.NewServeMux()
	newSiteConfigRelay(upstream.URL, "secret-key").Mount(mux)

	for i := 0; i < 2; i++ {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/site/config", nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Hello.") {
			t.Fatalf("req %d = %d %s", i, rec.Code, rec.Body.String())
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 cached upstream hit, got %d", hits.Load())
	}

	recPost := httptest.NewRecorder()
	mux.ServeHTTP(recPost, httptest.NewRequest(http.MethodPost, "/api/site/config", nil))
	if recPost.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST = %d, want 405", recPost.Code)
	}
}
