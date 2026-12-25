package mcp

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	mcpauth "pkg.krewire.com/go/mcp/auth"
	mcpserver "pkg.krewire.com/go/mcp/server"
	"pkg.krewire.com/go/security/auth/audit"
	"pkg.krewire.com/go/security/auth/identity"
	"pkg.krewire.com/go/security/auth/rbac"
	"pkg.krewire.com/go/security/auth/sso"
	"pkg.krewire.com/go/security/license"
)

// Security error codes aligned with pkg.krewire.com/go/mcp/server.
const (
	CodeUnauthenticated = mcpserver.CodeUnauthenticated
	CodeTierRequired    = mcpserver.CodeTierRequired
	CodeForbidden       = mcpserver.CodeForbidden
	CodeRateLimited     = mcpserver.CodeRateLimited
)

// SecurityConfig configures authentication, SSO, tiering, RBAC, and audit
// logging for the Krewire remote MCP server.
type SecurityConfig struct {
	Authenticator  mcpauth.Authenticator
	AllowAnonymous bool
	EnforcePolicy  bool
	RBAC           *rbac.Evaluator
	TierLimiter    *mcpserver.TierLimiter
	AuditLedger    audit.Ledger
	OIDCSSO        *mcpauth.OIDCSSOHandler
	SAMLSSO        *mcpauth.SAMLSSOHandler
	ToolPolicies   map[string]mcpserver.Policy
}

// DefaultToolPolicies returns the RBAC and tiering policies for Krewire MCP tools.
func DefaultToolPolicies(allowAnon bool) map[string]mcpserver.Policy {
	readPolicy := mcpserver.Policy{
		MinTier:            license.TierFree,
		RequiredPermission: rbac.Permission{Resource: "docs", Action: "read"},
		AllowAnonymous:     allowAnon,
	}
	scaffoldPolicy := mcpserver.Policy{
		MinTier:            license.TierPro,
		RequiredPermission: rbac.Permission{Resource: "apps", Action: "create"},
		AllowAnonymous:     false,
	}
	return map[string]mcpserver.Policy{
		"get_ecosystem":           readPolicy,
		"get_architecture_rules":  readPolicy,
		"check_layering_rule":     readPolicy,
		"search_docs":             readPolicy,
		"get_doc":                 readPolicy,
		"list_docs":               readPolicy,
		"list_components":         readPolicy,
		"get_component":           readPolicy,
		"get_cli_commands":        readPolicy,
		"generate_migration":      scaffoldPolicy,
		"scaffold_project_config": scaffoldPolicy,
	}
}

func (c *SecurityConfig) withDefaults() *SecurityConfig {
	if c == nil {
		return nil
	}
	if c.RBAC == nil {
		c.RBAC = rbac.NewEvaluator()
	}
	if c.TierLimiter == nil {
		c.TierLimiter = mcpserver.NewTierLimiter(mcpserver.DefaultTierQuotas(), time.Minute)
	}
	if c.ToolPolicies == nil {
		c.ToolPolicies = DefaultToolPolicies(c.AllowAnonymous)
	}
	return c
}

// SecurityConfigFromEnv builds a SecurityConfig from environment variables.
// When no auth environment variables are set, it returns nil so public docs
// mode remains active without breaking unauthenticated clients.
func SecurityConfigFromEnv() *SecurityConfig {
	jwtSecret := strings.TrimSpace(os.Getenv("MCP_JWT_SECRET"))
	requireAuth := os.Getenv("MCP_REQUIRE_AUTH") == "1"
	enforcePolicy := os.Getenv("MCP_ENFORCE_POLICY") == "1"
	oidcIssuer := strings.TrimSpace(os.Getenv("MCP_OIDC_ISSUER"))
	samlEntityID := strings.TrimSpace(os.Getenv("MCP_SAML_ENTITY_ID"))
	authURL := strings.TrimSpace(os.Getenv("AUTH_URL"))

	if authURL == "" && jwtSecret == "" && !requireAuth && !enforcePolicy && oidcIssuer == "" && samlEntityID == "" {
		return nil
	}

	var authenticators []mcpauth.Authenticator
	if authURL != "" {
		authenticators = append(authenticators, mcpauth.NewKrewireAuthenticator(authURL))
	}
	if jwtSecret != "" {
		authenticators = append(authenticators, &mcpauth.JWTAuthenticator{
			Secret:   []byte(jwtSecret),
			Issuer:   strings.TrimSpace(os.Getenv("MCP_JWT_ISSUER")),
			Audience: strings.TrimSpace(os.Getenv("MCP_JWT_AUDIENCE")),
		})
	}
	if os.Getenv("MCP_ALLOW_PAT") == "1" {
		authenticators = append(authenticators, &mcpauth.PATAuthenticator{
			Service: identity.NewTokenService(identity.NewMemoryTokenStore(), nil),
		})
	}

	var issuer *mcpauth.SessionIssuer
	if jwtSecret != "" {
		issuer = &mcpauth.SessionIssuer{
			Secret:   []byte(jwtSecret),
			Issuer:   strings.TrimSpace(os.Getenv("MCP_JWT_ISSUER")),
			Audience: strings.TrimSpace(os.Getenv("MCP_JWT_AUDIENCE")),
			TTL:      time.Hour,
		}
	}

	var oidcHandler *mcpauth.OIDCSSOHandler
	if oidcIssuer != "" {
		if prov, err := sso.NewOIDCProvider(sso.OIDCConfig{
			Name:         "oidc",
			ClientID:     os.Getenv("MCP_OIDC_CLIENT_ID"),
			ClientSecret: os.Getenv("MCP_OIDC_CLIENT_SECRET"),
			AuthURL:      os.Getenv("MCP_OIDC_AUTH_URL"),
			TokenURL:     os.Getenv("MCP_OIDC_TOKEN_URL"),
			UserInfoURL:  os.Getenv("MCP_OIDC_USERINFO_URL"),
			JWKSURL:      os.Getenv("MCP_OIDC_JWKS_URL"),
			Issuer:       oidcIssuer,
			RedirectURL:  os.Getenv("MCP_OIDC_REDIRECT_URL"),
		}); err == nil {
			authenticators = append(authenticators, &mcpauth.OIDCAuthenticator{Provider: prov})
			if issuer != nil {
				oidcHandler = mcpauth.NewOIDCSSOHandler(prov, issuer, mcpauth.ClaimMapper{})
			}
		}
	}

	var samlHandler *mcpauth.SAMLSSOHandler
	if samlEntityID != "" && issuer != nil {
		samlHandler = mcpauth.NewSAMLSSOHandler(sso.SAMLConfig{
			EntityID:       samlEntityID,
			ACSURL:         os.Getenv("MCP_SAML_ACS_URL"),
			IdPEntityID:    os.Getenv("MCP_SAML_IDP_ENTITY_ID"),
			IdPCertificate: os.Getenv("MCP_SAML_IDP_CERT"),
		}, issuer, mcpauth.ClaimMapper{})
	}

	posture := license.EvaluateFromEnv()
	var comp mcpauth.Authenticator
	if len(authenticators) > 0 {
		comp = &mcpauth.CompositeAuthenticator{
			Authenticators: authenticators,
			TierResolver:   mcpauth.StaticLicenseTierResolver{Posture: posture},
		}
	}

	return (&SecurityConfig{
		Authenticator:  comp,
		AllowAnonymous: !requireAuth,
		EnforcePolicy:  enforcePolicy || requireAuth,
		RBAC:           rbac.NewEvaluator(),
		TierLimiter:    mcpserver.NewTierLimiter(mcpserver.DefaultTierQuotas(), time.Minute),
		AuditLedger:    audit.NewMemoryLedger(),
		OIDCSSO:        oidcHandler,
		SAMLSSO:        samlHandler,
	}).withDefaults()
}

func (c *SecurityConfig) authenticateRequest(r *http.Request) (context.Context, *mcpauth.Principal, int, error) {
	if c == nil {
		return r.Context(), nil, http.StatusOK, nil
	}
	cred := mcpauth.ExtractCredential(r)
	if c.Authenticator == nil {
		if c.AllowAnonymous && cred.BearerToken == "" && cred.APIKey == "" {
			return r.Context(), nil, http.StatusOK, nil
		}
		return nil, nil, http.StatusUnauthorized, errors.New("authenticator not configured")
	}

	p, err := c.Authenticator.Authenticate(r.Context(), cred)
	if err != nil {
		if c.AllowAnonymous && errors.Is(err, mcpauth.ErrUnauthenticated) {
			return r.Context(), nil, http.StatusOK, nil
		}
		c.recordAudit(r.Context(), nil, "auth.failure", "mcp", r.URL.Path, "failure", map[string]any{
			"reason": err.Error(),
		})
		return nil, nil, http.StatusUnauthorized, err
	}

	return mcpauth.WithPrincipal(r.Context(), p), p, http.StatusOK, nil
}

func (c *SecurityConfig) recordAudit(ctx context.Context, p *mcpauth.Principal, action, resource, targetID, status string, meta map[string]any) {
	if c == nil || c.AuditLedger == nil {
		return
	}
	actorID := "anonymous"
	tenantID := ""
	if p != nil {
		actorID = p.UserID
		tenantID = p.TenantID
	}
	_ = c.AuditLedger.Record(ctx, &audit.Event{
		Timestamp: time.Now().UTC(),
		ActorID:   actorID,
		TenantID:  tenantID,
		Action:    action,
		Resource:  resource,
		TargetID:  targetID,
		Status:    status,
		Source:    "krewire.com/mcp",
		Metadata:  meta,
	})
}

func mapPolicyError(err error) *Error {
	switch {
	case errors.Is(err, mcpserver.ErrUnauthenticated):
		return &Error{Code: CodeUnauthenticated, Message: err.Error()}
	case errors.Is(err, mcpserver.ErrTierRequired), errors.Is(err, mcpserver.ErrFeatureRequired):
		return &Error{Code: CodeTierRequired, Message: err.Error()}
	case errors.Is(err, mcpserver.ErrForbidden):
		return &Error{Code: CodeForbidden, Message: err.Error()}
	case errors.Is(err, mcpserver.ErrRateLimited):
		return &Error{Code: CodeRateLimited, Message: err.Error()}
	default:
		return &Error{Code: CodeInternalError, Message: err.Error()}
	}
}

func (s *Server) listToolsForContext(ctx context.Context) map[string]any {
	res := s.listTools()
	if s.security == nil || !s.security.EnforcePolicy {
		return res
	}
	rawTools, ok := res["tools"].([]map[string]any)
	if !ok {
		return res
	}
	principal := mcpauth.PrincipalFromContext(ctx)
	filtered := make([]map[string]any, 0, len(rawTools))
	for _, t := range rawTools {
		name, _ := t["name"].(string)
		pol, hasPol := s.security.ToolPolicies[name]
		if !hasPol {
			pol = mcpserver.Policy{AllowAnonymous: s.security.AllowAnonymous}
		}
		defaultPerm := rbac.Permission{Resource: "tools", Action: name}
		if err := mcpserver.Authorize(s.security.RBAC, principal, "", pol, defaultPerm); err == nil {
			filtered = append(filtered, t)
		}
	}
	return map[string]any{"tools": filtered}
}
