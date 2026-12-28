package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAgenciesRelay_ServiceRequestForwardsWithAPIKey(t *testing.T) {
	var gotPath, gotKey string
	var gotBody map[string]any
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotKey = r.Header.Get("X-API-Key")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"req-1"}`))
	}))
	defer upstream.Close()

	mux := http.NewServeMux()
	newAgenciesRelay(agenciesRelayConfig{
		dashAPIURL: upstream.URL + "/",
		apiKey:     "secret-relay-key",
	}).Mount(mux)

	payload := `{"name":"Alice","email":"alice@example.com","company":"Acme","service_type":"Web Application","project_brief":"Build portal","status":"approved"}`
	req := httptest.NewRequest(http.MethodPost, "/api/agencies/requests", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (%s)", rec.Code, rec.Body.String())
	}
	if gotPath != "/agencies/requests" {
		t.Errorf("upstream path = %q, want /agencies/requests", gotPath)
	}
	if gotKey != "secret-relay-key" {
		t.Errorf("upstream X-API-Key = %q, want secret-relay-key", gotKey)
	}
	if _, leaked := gotBody["status"]; leaked {
		t.Errorf("unexpected field status forwarded: %v", gotBody)
	}
	if strings.Contains(rec.Body.String(), "secret-relay-key") {
		t.Fatal("API key leaked in response body")
	}
}

func TestAgenciesRelay_PartnerApplyWhitelistsFields(t *testing.T) {
	var gotPath, gotKey string
	var gotBody map[string]any
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotKey = r.Header.Get("X-API-Key")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"p-1","status":"pending"}`))
	}))
	defer upstream.Close()

	mux := http.NewServeMux()
	newAgenciesRelay(agenciesRelayConfig{
		dashAPIURL: upstream.URL,
		apiKey:     "secret-relay-key",
	}).Mount(mux)

	payload := `{"name":"Studio X","contact_email":"hi@studiox.test","website_url":"https://studiox.test","tagline":"We build","status":"approved","featured":true}`
	req := httptest.NewRequest(http.MethodPost, "/api/agencies/partners/apply", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (%s)", rec.Code, rec.Body.String())
	}
	if gotPath != "/agencies/partners/apply" {
		t.Errorf("upstream path = %q, want /agencies/partners/apply", gotPath)
	}
	if gotKey != "secret-relay-key" {
		t.Errorf("upstream X-API-Key = %q, want secret-relay-key", gotKey)
	}
	for _, forbidden := range []string{"status", "featured", "id"} {
		if _, ok := gotBody[forbidden]; ok {
			t.Errorf("forbidden field %q forwarded to upstream", forbidden)
		}
	}
}

func TestAgenciesRelay_ErrorsAndLimits(t *testing.T) {
	mux := http.NewServeMux()
	newAgenciesRelay(agenciesRelayConfig{
		dashAPIURL: "http://127.0.0.1:1",
		apiKey:     "k",
		rateLimit:  2,
		rateWindow: time.Minute,
	}).Mount(mux)

	t.Run("method not allowed", func(t *testing.T) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/agencies/requests", nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("status = %d, want 405", rec.Code)
		}
	})

	t.Run("unconfigured returns 503", func(t *testing.T) {
		unconf := http.NewServeMux()
		newAgenciesRelay(agenciesRelayConfig{}).Mount(unconf)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/agencies/requests", strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		unconf.ServeHTTP(rec, req)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503", rec.Code)
		}
	})

	t.Run("validation error", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/agencies/requests", strings.NewReader(`{"name":"A"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Real-IP", "10.0.0.1")
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
	})

	t.Run("body too large", func(t *testing.T) {
		rec := httptest.NewRecorder()
		big := bytes.Repeat([]byte("a"), agenciesMaxBodyBytes+1)
		req := httptest.NewRequest(http.MethodPost, "/api/agencies/requests", io.NopCloser(bytes.NewReader(big)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Real-IP", "10.0.0.2")
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("status = %d, want 413", rec.Code)
		}
	})

	t.Run("rate limit", func(t *testing.T) {
		for i := 0; i < 3; i++ {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/agencies/requests", strings.NewReader(`{}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Real-IP", "10.0.0.3")
			mux.ServeHTTP(rec, req)
			if i == 2 && rec.Code != http.StatusTooManyRequests {
				t.Fatalf("attempt %d status = %d, want 429", i+1, rec.Code)
			}
		}
	})

	t.Run("upstream down returns 502", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/agencies/requests", strings.NewReader(`{"name":"A","email":"a@b.com","project_brief":"hi"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Real-IP", "10.0.0.4")
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadGateway {
			t.Fatalf("status = %d, want 502", rec.Code)
		}
	})
}
