package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/krewire/krewire.com/apps/mcp/mcp"
	mcpauth "pkg.krewire.com/go/mcp/auth"
	mcpserver "pkg.krewire.com/go/mcp/server"
	secauth "pkg.krewire.com/go/security/auth"
	"pkg.krewire.com/go/security/auth/audit"
	"pkg.krewire.com/go/security/auth/identity"
	"pkg.krewire.com/go/security/auth/rbac"
	"pkg.krewire.com/go/security/license"
)

var remoteTestSecret = []byte("0123456789abcdef0123456789abcdef")

func mintRemoteJWT(t *testing.T, sub, tenant, tier string, roles []string) string {
	t.Helper()
	claims := secauth.DefaultClaims(sub, time.Hour)
	claims["tenant_id"] = tenant
	claims["tier"] = tier
	claims["roles"] = roles
	tok, err := secauth.SignJWT(remoteTestSecret, claims)
	if err != nil {
		t.Fatalf("SignJWT: %v", err)
	}
	return tok
}

func doRemoteRPC(h http.Handler, token, apiKey, method string, params any) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  method,
		"params":  params,
	})
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if apiKey != "" {
		req.Header.Set("X-API-Key", apiKey)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRemoteMCP_AuthTieringRBACAndAudit(t *testing.T) {
	ctx := context.Background()
	patStore := identity.NewMemoryTokenStore()
	patSvc := identity.NewTokenService(patStore, nil)
	patPlain, _, err := patSvc.Generate(ctx, "bot_1", "tenant_pro", []string{"developer", "viewer"}, time.Hour)
	if err != nil {
		t.Fatalf("Generate PAT: %v", err)
	}

	ledger := audit.NewMemoryLedger()
	srv := mcp.NewServer(nil)
	srv.SetSecurity(&mcp.SecurityConfig{
		Authenticator: &mcpauth.CompositeAuthenticator{
			Authenticators: []mcpauth.Authenticator{
				&mcpauth.JWTAuthenticator{Secret: remoteTestSecret},
				&mcpauth.PATAuthenticator{
					Service: patSvc,
					TierLookup: func(_ context.Context, _ *identity.PersonalAccessToken) (string, []string) {
						return license.TierPro, nil
					},
				},
			},
		},
		AllowAnonymous: false,
		EnforcePolicy:  true,
		RBAC:           rbac.NewEvaluator(),
		TierLimiter: mcpserver.NewTierLimiter(map[string]mcpserver.TierQuota{
			license.TierFree: {RequestsPerMinute: 2},
			license.TierPro:  {RequestsPerMinute: 10},
		}, time.Minute),
		AuditLedger: ledger,
	})

	mux := http.NewServeMux()
	mcp.NewHTTPTransport(srv).Mount(mux, "/mcp")

	// 1. Unauthenticated request fails closed (401).
	if rec := doRemoteRPC(mux, "", "", "tools/list", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauthenticated, got %d", rec.Code)
	}

	// 2. Free-tier viewer can call read-only tools, but is denied scaffold_project_config (402).
	freeViewer := mintRemoteJWT(t, "u_free", "t_free", license.TierFree, []string{"viewer"})
	if rec := doRemoteRPC(mux, freeViewer, "", "tools/call", map[string]any{
		"name":      "get_ecosystem",
		"arguments": map[string]any{},
	}); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 get_ecosystem for free viewer, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doRemoteRPC(mux, freeViewer, "", "tools/call", map[string]any{
		"name":      "scaffold_project_config",
		"arguments": map[string]any{"template": "web", "name": "app"},
	}); rec.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 tier required for free tier scaffold, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3. Free-tier 3rd request hits rate limit (429 + Retry-After).
	limited := doRemoteRPC(mux, freeViewer, "", "tools/call", map[string]any{
		"name":      "get_ecosystem",
		"arguments": map[string]any{},
	})
	if limited.Code != http.StatusTooManyRequests || limited.Header().Get("Retry-After") == "" {
		t.Fatalf("expected 429 with Retry-After, got %d", limited.Code)
	}

	// 4. Pro-tier viewer is denied scaffold_project_config by RBAC (403 Forbidden).
	proViewer := mintRemoteJWT(t, "u_pro_v", "t_pro", license.TierPro, []string{"viewer"})
	if rec := doRemoteRPC(mux, proViewer, "", "tools/call", map[string]any{
		"name":      "scaffold_project_config",
		"arguments": map[string]any{"template": "web", "name": "app"},
	}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 RBAC denial for pro viewer, got %d: %s", rec.Code, rec.Body.String())
	}

	// 5. Pro-tier developer via PAT (X-API-Key) succeeds on scaffold_project_config.
	if rec := doRemoteRPC(mux, "", patPlain, "tools/call", map[string]any{
		"name":      "scaffold_project_config",
		"arguments": map[string]any{"template": "web", "name": "app"},
	}); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for pro developer PAT, got %d: %s", rec.Code, rec.Body.String())
	}

	// 6. Verify audit chain recorded events.
	report, err := ledger.Verify(ctx)
	if err != nil || report.Checked == 0 {
		t.Fatalf("expected valid audit chain, got report=%+v err=%v", report, err)
	}
}
