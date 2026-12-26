package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	mcpauth "pkg.krewire.com/go/mcp/auth"
	mcpserver "pkg.krewire.com/go/mcp/server"
	"pkg.krewire.com/go/security/auth/rbac"
)

// Request represents a JSON-RPC 2.0 request or notification.
type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// Response represents a JSON-RPC 2.0 response.
type Response struct {
	JSONRPC string `json:"jsonrpc"`
	ID      any    `json:"id"`
	Result  any    `json:"result,omitempty"`
	Error   *Error `json:"error,omitempty"`
}

// Error represents a JSON-RPC 2.0 error object.
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// Standard JSON-RPC error codes.
const (
	CodeParseError     = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeInternalError  = -32603
)

// ServerVersion is the released version of the remote Krewire MCP server.
const ServerVersion = "0.2.4"

// ServerStatus separates process liveness from documentation readiness.
//
// Status is "ready" only when the documentation index is fully built. It is
// "degraded" when the server runs with a partial, empty, or missing index
// (only possible when degraded operation is explicitly allowed at startup).
type ServerStatus struct {
	Status           string            `json:"status"` // "ready" or "degraded"
	Live             bool              `json:"live"`
	Ready            bool              `json:"ready"`
	Server           string            `json:"server"`
	Version          string            `json:"version"`
	Uptime           string            `json:"uptime"`
	DocsStatus       string            `json:"docs_status"`
	DocsIndexed      int               `json:"docs_indexed"`
	Docs             IndexInfo         `json:"docs"`
	ComponentsLoaded int               `json:"components_loaded"`
	Transport        string            `json:"transport"`
	Endpoints        map[string]string `json:"endpoints"`
}

// Server coordinates public MCP protocol interactions for Krewire documentation and ecosystem.
type Server struct {
	docs       *DocIndexer
	components *ComponentCatalog
	startTime  time.Time
	security   *SecurityConfig
}

// NewServer initializes the Krewire public MCP Server.
// It guarantees non-nil indexer and component catalog.
func NewServer(docs *DocIndexer) *Server {
	if docs == nil {
		docs, _ = NewDocIndexer(nil)
	}
	return &Server{
		docs:       docs,
		components: NewComponentCatalog(),
		startTime:  time.Now(),
	}
}

// SetSecurity attaches an optional SecurityConfig for authentication, SSO,
// license tiering, RBAC, and audit logging.
func (s *Server) SetSecurity(cfg *SecurityConfig) {
	s.security = cfg.withDefaults()
}

// Status returns the liveness and readiness state of the server.
// It never panics, whatever the state of the documentation index.
func (s *Server) Status() ServerStatus {
	info := s.docs.Info()
	overall := "ready"
	if !info.Ready {
		overall = "degraded"
	}
	return ServerStatus{
		Status:           overall,
		Live:             true,
		Ready:            info.Ready,
		Server:           "krewire",
		Version:          ServerVersion,
		Uptime:           time.Since(s.startTime).Round(time.Second).String(),
		DocsStatus:       string(info.Status),
		DocsIndexed:      info.DocumentsIndexed,
		Docs:             info,
		ComponentsLoaded: s.components.Count(),
		Transport:        "http+sse",
		Endpoints: map[string]string{
			"mcp":            "/mcp",
			"health":         "/mcp/health",
			"ready":          "/mcp/ready",
			"legacy_sse":     "/mcp/sse",
			"legacy_message": "/mcp/message",
		},
	}
}

// HandleRequest processes an incoming JSON-RPC request and returns a response,
// or nil if the request was a notification.
func (s *Server) HandleRequest(ctx context.Context, req Request) *Response {
	if req.ID == nil && strings.HasPrefix(req.Method, "notifications/") {
		return nil // Notifications receive no response
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		return &Response{JSONRPC: "2.0", ID: req.ID, Error: &Error{Code: CodeInvalidRequest, Message: "invalid request: jsonrpc must be \"2.0\" and method is required"}}
	}

	if s.security != nil && s.security.EnforcePolicy && req.Method != "initialize" && req.Method != "ping" {
		p := mcpauth.PrincipalFromContext(ctx)
		if p == nil && !s.security.AllowAnonymous {
			return &Response{JSONRPC: "2.0", ID: req.ID, Error: &Error{Code: CodeUnauthenticated, Message: "authentication required"}}
		}
		if p != nil && s.security.TierLimiter != nil {
			key := "user:" + p.UserID
			if p.TenantID != "" {
				key = "tenant:" + p.TenantID
			}
			if ok, retryAfter, _ := s.security.TierLimiter.Allow(key, p.EffectiveTier()); !ok {
				s.security.recordAudit(ctx, p, "mcp.quota.exceeded", "mcp", req.Method, "denied", map[string]any{
					"tier":        p.EffectiveTier(),
					"retry_after": retryAfter.Seconds(),
				})
				return &Response{JSONRPC: "2.0", ID: req.ID, Error: &Error{
					Code:    CodeRateLimited,
					Message: mcpserver.ErrRateLimited.Error(),
					Data:    map[string]any{"retry_after_seconds": int(retryAfter.Seconds()), "tier": p.EffectiveTier()},
				}}
			}
		}
	}

	res, err := s.dispatch(ctx, req.Method, req.Params)
	if err != nil {
		return &Response{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   err,
		}
	}

	return &Response{
		JSONRPC: "2.0",
		ID:      req.ID,
		Result:  res,
	}
}

func (s *Server) dispatch(ctx context.Context, method string, paramsRaw json.RawMessage) (any, *Error) {
	switch method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if len(paramsRaw) > 0 {
			if err := json.Unmarshal(paramsRaw, &p); err != nil {
				return nil, &Error{Code: CodeInvalidParams, Message: "invalid initialize parameters"}
			}
		}
		return map[string]any{
			"protocolVersion": NegotiateProtocolVersion(p.ProtocolVersion),
			"capabilities": map[string]any{
				"tools":     map[string]any{},
				"resources": map[string]any{},
				"prompts":   map[string]any{},
			},
			"serverInfo": map[string]any{
				"name":    "krewire",
				"version": ServerVersion,
			},
			"instructions": fmt.Sprintf("Model Context Protocol (MCP) server for developers building projects with the Krewire ecosystem. Provides lexical documentation search, the %d-component .kiw UI catalog generated from pkg.krewire.com/go/ui (krewire/go), Go package recommendations, zero-config CLI workflows, and ORM migration scaffolding.", s.components.Count()),
		}, nil

	case "ping":
		return map[string]any{}, nil

	case "resources/list":
		return map[string]any{"resources": s.resourceList()}, nil

	case "resources/read":
		var p struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(paramsRaw, &p); err != nil {
			return nil, &Error{Code: CodeInvalidParams, Message: "invalid resource uri parameter"}
		}
		text, err := s.readResource(p.URI)
		if err != nil {
			return nil, &Error{Code: CodeResourceNotFound, Message: err.Error(), Data: map[string]any{"uri": p.URI}}
		}
		return map[string]any{
			"contents": []map[string]any{
				{
					"uri":      p.URI,
					"mimeType": "application/json",
					"text":     text,
				},
			},
		}, nil

	case "prompts/list":
		return map[string]any{"prompts": promptList()}, nil

	case "prompts/get":
		var p struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(paramsRaw, &p); err != nil {
			return nil, &Error{Code: CodeInvalidParams, Message: "invalid prompt parameters"}
		}
		return s.getPrompt(p.Name)

	case "tools/list":
		return s.listToolsForContext(ctx), nil

	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
			TenantID  string          `json:"tenant_id,omitempty"`
		}
		if err := json.Unmarshal(paramsRaw, &p); err != nil || strings.TrimSpace(p.Name) == "" {
			return nil, &Error{Code: CodeInvalidParams, Message: "invalid tool call parameters: 'name' is required"}
		}
		if s.security != nil && s.security.EnforcePolicy {
			principal := mcpauth.PrincipalFromContext(ctx)
			pol, hasPol := s.security.ToolPolicies[p.Name]
			if !hasPol {
				pol = mcpserver.Policy{AllowAnonymous: s.security.AllowAnonymous}
			}
			defaultPerm := rbac.Permission{Resource: "tools", Action: p.Name}
			if err := mcpserver.Authorize(s.security.RBAC, principal, p.TenantID, pol, defaultPerm); err != nil {
				s.security.recordAudit(ctx, principal, "mcp.tool.denied", "tools", p.Name, "denied", map[string]any{"reason": err.Error()})
				return nil, mapPolicyError(err)
			}
			s.security.recordAudit(ctx, principal, "mcp.tool.call", "tools", p.Name, "success", nil)
		}
		res, rpcErr := s.callTool(ctx, p.Name, p.Arguments)
		if rpcErr != nil {
			return nil, rpcErr
		}
		return res, nil

	default:
		return nil, &Error{Code: CodeMethodNotFound, Message: fmt.Sprintf("method %q not found", method)}
	}
}

func (s *Server) readResource(uri string) (string, error) {
	switch uri {
	case "krewire://docs/toc":
		docs := s.docs.List("en")
		b, _ := json.MarshalIndent(docs, "", "  ")
		return string(b), nil

	case "krewire://ecosystem":
		manifest := PublicEcosystemManifest()
		b, _ := json.MarshalIndent(manifest, "", "  ")
		return string(b), nil

	case "krewire://components":
		b, _ := json.MarshalIndent(ListComponentsResult{Count: s.components.Count(), Total: s.components.Count(),
			Categories: s.components.Categories(), Catalog: s.components.Info(), Components: s.components.List("")}, "", "  ")
		return string(b), nil

	case "krewire://architecture-rules", "krewire://rules":
		rules := GetArchitectureRules()
		b, _ := json.MarshalIndent(rules, "", "  ")
		return string(b), nil

	default:
		return "", fmt.Errorf("unknown resource uri: %s", uri)
	}
}

func (s *Server) getPrompt(name string) (any, *Error) {
	switch name {
	case "krewire-architect":
		return map[string]any{
			"description": "Guidance for building projects with Krewire",
			"messages": []map[string]any{
				{
					"role": "user",
					"content": map[string]any{
						"type": "text",
						"text": "You are helping a developer build their own project using the Krewire ecosystem. Krewire is zero-configuration by default (krew infers pages/, content/, go.mod, and i18n locales automatically). Recommend only the specific github.com/krewire/* modules they need (krewire/web, krewire/orm, krewire/cache, ui/components, hub/sqlite, pkg.krewire.com/go/data/db/postgres, etc.), keep binaries Go-first (CGO_ENABLED=0), sanitize user file paths with sec.SafePath, and start simple (site/book/app) before extracting workers or microservices.",
					},
				},
			},
		}, nil

	case "kui-component-builder":
		return map[string]any{
			"description": "Guidance on authoring .kiw components with KrewireCSS and KrewireTS",
			"messages": []map[string]any{
				{
					"role": "user",
					"content": map[string]any{
						"type": "text",
						"text": "Write a clean, modern .kiw component for a Krewire project. Use Go html/template syntax, scoped <style> blocks or KrewireCSS utility classes (kui-*), and KrewireTS data-kui-* attributes for declarative interactivity (toggles, tabs, modals, drawers, scroll-reveal) with zero Node.js or npm dependencies.",
					},
				},
			},
		}, nil

	case "krewire-migrator":
		return map[string]any{
			"description": "Guidance on writing Go database migrations with krewire/orm",
			"messages": []map[string]any{
				{
					"role": "user",
					"content": map[string]any{
						"type": "text",
						"text": "Write a programmatic Go database migration using pkg.krewire.com/go/data/migrate and data/schema ('s.CreateTable(\"table\", func(t *schema.Table) { ... })'). Pair with pkg.krewire.com/go/data/db/sqlite, pkg.krewire.com/go/data/db/postgres, or pkg.krewire.com/go/data/db/mysql so the same domain logic works across databases.",
					},
				},
			},
		}, nil

	default:
		return nil, &Error{Code: CodeInvalidParams, Message: fmt.Sprintf("prompt %q not found", name)}
	}
}

// resourceList returns the advertised resources.
func (s *Server) resourceList() []map[string]any {
	return []map[string]any{
		{
			"uri":         "krewire://docs/toc",
			"name":        "Documentation Table of Contents",
			"description": "Hierarchical index of all Krewire documentation chapters and guides",
			"mimeType":    "application/json",
		},
		{
			"uri":         "krewire://ecosystem",
			"name":        "Krewire Packages & Adapters",
			"description": "Versioned ecosystem manifest: repositories, layers, lifecycle status, visibility, public package scopes, and provenance (same data as get_ecosystem)",
			"mimeType":    "application/json",
		},
		{
			"uri":         "krewire://components",
			"name":        "Krewire UI Component Catalog",
			"description": componentsSummary(s),
			"mimeType":    "application/json",
		},
		{
			"uri":         "krewire://architecture-rules",
			"name":        "Krewire Best Practices & Patterns",
			"description": "Production best practices for Krewire projects: Go-first CGO_ENABLED=0 binaries, SafePath, swappable hub adapters, and zero-config conventions",
			"mimeType":    "application/json",
		},
		{
			"uri":         "krewire://rules",
			"name":        "Architecture Rules Alias",
			"description": "Canonical alias for krewire://architecture-rules",
			"mimeType":    "application/json",
		},
	}
}

// promptList returns the advertised prompts.
func promptList() []map[string]any {
	return []map[string]any{
		{
			"name":        "krewire-architect",
			"description": "Guidance for building apps, sites, docs, CLIs, and services with Krewire's zero-config workflow and modular Go packages.",
		},
		{
			"name":        "kui-component-builder",
			"description": "Guidance on building accessible .kiw components with KrewireCSS (kui-*) and KrewireTS (data-kui-*).",
		},
		{
			"name":        "krewire-migrator",
			"description": "Instructions for writing code-first Go database migrations with krewire/orm/migrate and hub adapters.",
		},
	}
}
