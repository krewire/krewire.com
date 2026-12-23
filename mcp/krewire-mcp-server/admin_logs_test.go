package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAdminLogsHandler_AuthAndListing(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "krewire_20261223T131500Z_log_deadbeef.log")
	if err := os.WriteFile(logPath, []byte("log_id=log_deadbeef\nstatus=403\nmessage=csrf token mismatch\n"), 0o640); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	authStub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/userinfo" {
			c, err := r.Cookie("krewire_session")
			if err != nil || c.Value != "admin_sess" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"email": "admin@krewire.com",
				"roles": []string{"org_admin"},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer authStub.Close()

	t.Setenv("KREWIRE_LOG_DIR", dir)
	t.Setenv("AUTH_URL", authStub.URL)
	t.Setenv("AUTH_PUBLIC_URL", "https://auth.krewire.com")

	h := newAdminLogsHandler()

	// Unauthenticated browser redirects to Auth login
	reqUnauth := httptest.NewRequest(http.MethodGet, "/admin/logs/", nil)
	reqUnauth.Header.Set("Accept", "text/html")
	recUnauth := httptest.NewRecorder()
	h.serveHTTP(recUnauth, reqUnauth)
	if recUnauth.Code != http.StatusFound {
		t.Fatalf("unauthenticated status = %d, want 302", recUnauth.Code)
	}

	// Authenticated admin sees log list and content
	reqAuth := httptest.NewRequest(http.MethodGet, "/admin/logs/?file=krewire_20261223T131500Z_log_deadbeef.log", nil)
	reqAuth.Header.Set("Accept", "text/html")
	reqAuth.AddCookie(&http.Cookie{Name: "krewire_session", Value: "admin_sess"})
	recAuth := httptest.NewRecorder()
	h.serveHTTP(recAuth, reqAuth)
	if recAuth.Code != http.StatusOK {
		t.Fatalf("authenticated status = %d, want 200: %s", recAuth.Code, recAuth.Body.String())
	}
	body := recAuth.Body.String()
	if !strings.Contains(body, "log_deadbeef") || !strings.Contains(body, "csrf token mismatch") {
		t.Fatalf("expected log content in HTML, got: %s", body)
	}
}
