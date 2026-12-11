package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ProtocolVersion is the MCP specification version supported.
const ProtocolVersion = "2024-11-05"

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
		Transport:        "sse+http",
		Endpoints: map[string]string{
			"sse":     "/mcp/sse",
			"message": "/mcp/message",
			"health":  "/mcp/health",
			"ready":   "/mcp/ready",
			"portal":  "/mcp",
		},
	}
}

// HandleRequest processes an incoming JSON-RPC request and returns a response,
// or nil if the request was a notification.
func (s *Server) HandleRequest(ctx context.Context, req Request) *Response {
	if req.ID == nil && strings.HasPrefix(req.Method, "notifications/") {
		return nil // Notifications receive no response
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
		return map[string]any{
			"protocolVersion": ProtocolVersion,
			"capabilities": map[string]any{
				"tools":     map[string]any{},
				"resources": map[string]any{},
				"prompts":   map[string]any{},
			},
			"serverInfo": map[string]any{
				"name":    "krewire",
				"version": ServerVersion,
			},
			"instructions": "Model Context Protocol (MCP) server for developers building projects with the Krewire ecosystem. Provides documentation search, 66 ready-to-use .kiw UI components, Go package recommendations, zero-config CLI workflows, and ORM migration scaffolding.",
		}, nil

	case "ping":
		return map[string]any{}, nil

	case "resources/list":
		return map[string]any{
			"resources": []map[string]any{
				{
					"uri":         "krewire://docs/toc",
					"name":        "Documentation Table of Contents",
					"description": "Hierarchical index of all Krewire documentation chapters and guides",
					"mimeType":    "application/json",
				},
				{
					"uri":         "krewire://ecosystem",
					"name":        "Krewire Packages & Adapters",
					"description": "Public Go modules, hub database/frontend adapters, and UI/TUI packages for building Krewire projects",
					"mimeType":    "application/json",
				},
				{
					"uri":         "krewire://components",
					"name":        "Krewire UI Component Catalog",
					"description": "66 ready-to-use .kiw UI components, props, variants, and markup templates",
					"mimeType":    "application/json",
				},
				{
					"uri":         "krewire://architecture-rules",
					"name":        "Krewire Best Practices & Patterns",
					"description": "Production best practices for Krewire projects: pure-Go CGO_ENABLED=0 binaries, SafePath, swappable hub adapters, and zero-config conventions",
					"mimeType":    "application/json",
				},
				{
					"uri":         "krewire://rules",
					"name":        "Architecture Rules Alias",
					"description": "Canonical alias for krewire://architecture-rules",
					"mimeType":    "application/json",
				},
			},
		}, nil

	case "resources/read":
		var p struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(paramsRaw, &p); err != nil {
			return nil, &Error{Code: CodeInvalidParams, Message: "invalid resource uri parameter"}
		}
		text, err := s.readResource(p.URI)
		if err != nil {
			return nil, &Error{Code: CodeInvalidParams, Message: err.Error()}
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
		return map[string]any{
			"prompts": []map[string]any{
				{
					"name":        "krewire-architect",
					"description": "Guidance for building apps, sites, docs, CLIs, and services with Krewire's zero-config workflow and modular Go packages.",
				},
				{
					"name":        "kiw-component-builder",
					"description": "Guidance on building accessible .kiw components with KrewireCSS (kui-*) and KrewireJS (data-kui-*).",
				},
				{
					"name":        "krewire-migrator",
					"description": "Instructions for writing code-first Go database migrations with krewire/orm/migrate and hub adapters.",
				},
			},
		}, nil

	case "prompts/get":
		var p struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(paramsRaw, &p); err != nil {
			return nil, &Error{Code: CodeInvalidParams, Message: "invalid prompt parameters"}
		}
		return s.getPrompt(p.Name)

	case "tools/list":
		return map[string]any{
			"tools": []map[string]any{
				{
					"name":        "search_docs",
					"description": "Lexical search over official Krewire documentation with TF-IDF field weighting and token-bounded excerpts.",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"query": map[string]any{
								"type":        "string",
								"description": "Search query keywords (e.g. 'orm postgres', 'kiw component', 'auth oidc')",
							},
							"locale": map[string]any{
								"type":        "string",
								"description": "Language code: 'en' (English) or 'id' (Indonesian), default: 'en'",
							},
							"limit": map[string]any{
								"type":        "integer",
								"description": "Maximum number of results to return (default: 5)",
							},
						},
						"required": []string{"query"},
					},
				},
				{
					"name":        "get_doc",
					"description": "Retrieve the full markdown content of an official Krewire documentation chapter.",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"path": map[string]any{
								"type":        "string",
								"description": "Documentation path or slug (e.g. '02-getting-started/01-quickstart')",
							},
							"locale": map[string]any{
								"type":        "string",
								"description": "Language code: 'en' or 'id', default: 'en'",
							},
						},
						"required": []string{"path"},
					},
				},
				{
					"name":        "list_docs",
					"description": "List all official Krewire documentation chapters and table of contents metadata.",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"locale": map[string]any{
								"type":        "string",
								"description": "Language code: 'en' or 'id', default: 'en'",
							},
						},
					},
				},
				{
					"name":        "list_components",
					"description": "List all 66 clean, modern .kiw UI components available in the Krewire design system.",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"category": map[string]any{
								"type":        "string",
								"description": "Optional category filter: actions, layout, feedback, forms, navigation, display, etc.",
							},
						},
					},
				},
				{
					"name":        "get_component",
					"description": "Get detailed properties, style variants, defaults, and code template for a .kiw UI component.",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"name": map[string]any{
								"type":        "string",
								"description": "Component name (e.g. Button, Card, Modal, Input, Badge)",
							},
						},
						"required": []string{"name"},
					},
				},
				{
					"name":        "get_ecosystem",
					"description": "List public Krewire Go modules, hub adapters (SQLite/Postgres/MySQL/Redis/Tailwind/Svelte/Vue), and UI/TUI packages you can import in your project.",
					"inputSchema": map[string]any{
						"type":       "object",
						"properties": map[string]any{},
					},
				},
				{
					"name":        "get_architecture_rules",
					"description": "Get practical best practices for building secure, fast, single-binary Go projects with Krewire (CGO_ENABLED=0, SafePath, swappable hub drivers, zero-config).",
					"inputSchema": map[string]any{
						"type":       "object",
						"properties": map[string]any{},
					},
				},
				{
					"name":        "recommend_packages",
					"description": "Recommend the exact Krewire Go modules (go get paths), krew CLI commands, and directory layout for what you want to build (app, site, book, cli, worker, service, gateway).",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"goal": map[string]any{
								"type":        "string",
								"description": "What you are building (e.g. 'fullstack web app with postgres', 'static site', 'documentation book', 'cli tool', 'background worker')",
							},
						},
						"required": []string{"goal"},
					},
				},
				{
					"name":        "generate_migration",
					"description": "Generate a code-first Go database migration template for github.com/krewire/krewire/orm/migrate.",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"table_name": map[string]any{
								"type":        "string",
								"description": "Target table name (e.g. 'users', 'posts', 'api_tokens')",
							},
							"migration_name": map[string]any{
								"type":        "string",
								"description": "Migration name slug (e.g. 'create_users_table')",
							},
						},
						"required": []string{"table_name"},
					},
				},
				{
					"name":        "scaffold_project_config",
					"description": "Generate a zero-configuration project starter (krew new command, directory layout, and entry file).",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"template": map[string]any{
								"type":        "string",
								"description": "Workload type: app, cli, site, book, worker, service, gateway, or infra",
							},
							"name": map[string]any{
								"type":        "string",
								"description": "Project identifier name",
							},
						},
					},
				},
				{
					"name":        "get_cli_commands",
					"description": "Get the canonical developer CLI command dictionary and usage options for krew.",
					"inputSchema": map[string]any{
						"type":       "object",
						"properties": map[string]any{},
					},
				},
			},
		}, nil

	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(paramsRaw, &p); err != nil {
			return nil, &Error{Code: CodeInvalidParams, Message: "invalid tool call parameters"}
		}
		resultText, structured, isErr := s.callTool(ctx, p.Name, p.Arguments)
		res := map[string]any{
			"content": []map[string]any{
				{
					"type": "text",
					"text": resultText,
				},
			},
			"isError": isErr,
		}
		if structured != nil {
			res["structuredContent"] = structured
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
		manifest := GetEcosystemManifest()
		b, _ := json.MarshalIndent(manifest, "", "  ")
		return string(b), nil

	case "krewire://components":
		comps := s.components.List("")
		b, _ := json.MarshalIndent(comps, "", "  ")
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
						"text": "You are helping a developer build their own project using the Krewire ecosystem. Krewire is zero-configuration by default (krew infers pages/, content/, go.mod, and i18n locales automatically). Recommend only the specific github.com/krewire/* modules they need (krewire/web, krewire/orm, krewire/cache, ui/components, hub/sqlite, hub/postgres, etc.), keep binaries pure Go (CGO_ENABLED=0), sanitize user file paths with sec.SafePath, and start simple (site/book/app) before extracting workers or microservices.",
					},
				},
			},
		}, nil

	case "kiw-component-builder":
		return map[string]any{
			"description": "Guidance on authoring .kiw components with KrewireCSS and KrewireJS",
			"messages": []map[string]any{
				{
					"role": "user",
					"content": map[string]any{
						"type": "text",
						"text": "Write a clean, modern .kiw component for a Krewire project. Use Go html/template syntax, scoped <style> blocks or KrewireCSS utility classes (kui-*), and KrewireJS data-kui-* attributes for declarative interactivity (toggles, tabs, modals, drawers, scroll-reveal) with zero Node.js or npm dependencies.",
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
						"text": "Write a programmatic Go database migration using github.com/krewire/krewire/orm/migrate and orm/schema ('s.CreateTable(\"table\", func(t *schema.Table) { ... })'). Pair with github.com/krewire/hub/sqlite, hub/postgres, or hub/mysql so the same domain logic works across databases.",
					},
				},
			},
		}, nil

	default:
		return nil, &Error{Code: CodeInvalidParams, Message: fmt.Sprintf("prompt %q not found", name)}
	}
}

func (s *Server) callTool(ctx context.Context, name string, argsRaw json.RawMessage) (resultText string, structured any, isErr bool) {
	switch name {
	case "search_docs":
		var p struct {
			Query  string `json:"query"`
			Locale string `json:"locale"`
			Limit  int    `json:"limit"`
		}
		if len(argsRaw) > 0 {
			if err := json.Unmarshal(argsRaw, &p); err != nil {
				errMsg := fmt.Sprintf("invalid arguments: %v", err)
				return errMsg, map[string]any{"error": map[string]any{"code": CodeInvalidParams, "message": errMsg}}, true
			}
		}
		if strings.TrimSpace(p.Query) == "" {
			errMsg := "query argument is required"
			return errMsg, map[string]any{"error": map[string]any{"code": CodeInvalidParams, "message": errMsg}}, true
		}
		results := s.docs.Search(p.Query, p.Locale, p.Limit)
		b, _ := json.MarshalIndent(results, "", "  ")
		return string(b), results, false

	case "get_doc":
		var p struct {
			Path   string `json:"path"`
			Locale string `json:"locale"`
		}
		if err := json.Unmarshal(argsRaw, &p); err != nil {
			errMsg := fmt.Sprintf("invalid arguments: %v", err)
			return errMsg, map[string]any{"error": map[string]any{"code": CodeInvalidParams, "message": errMsg}}, true
		}
		if strings.TrimSpace(p.Path) == "" {
			errMsg := "path argument is required. Use list_docs to view available paths."
			return errMsg, map[string]any{"error": map[string]any{"code": CodeInvalidParams, "message": errMsg}}, true
		}
		page, err := s.docs.Get(p.Path, p.Locale)
		if err != nil {
			errMsg := fmt.Sprintf("error retrieving doc: %v", err)
			return errMsg, map[string]any{"error": map[string]any{"code": CodeInvalidParams, "message": errMsg}}, true
		}
		b, _ := json.MarshalIndent(page, "", "  ")
		return string(b), page, false

	case "list_docs":
		var p struct {
			Locale string `json:"locale"`
		}
		if len(argsRaw) > 0 {
			_ = json.Unmarshal(argsRaw, &p)
		}
		docs := s.docs.List(p.Locale)
		b, _ := json.MarshalIndent(docs, "", "  ")
		return string(b), docs, false

	case "list_components":
		var p struct {
			Category string `json:"category"`
		}
		if len(argsRaw) > 0 {
			_ = json.Unmarshal(argsRaw, &p)
		}
		comps := s.components.List(p.Category)
		b, _ := json.MarshalIndent(comps, "", "  ")
		return string(b), comps, false

	case "get_component":
		var p struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(argsRaw, &p); err != nil {
			errMsg := fmt.Sprintf("invalid arguments: %v", err)
			return errMsg, map[string]any{"error": map[string]any{"code": CodeInvalidParams, "message": errMsg}}, true
		}
		if strings.TrimSpace(p.Name) == "" {
			errMsg := "name argument is required"
			return errMsg, map[string]any{"error": map[string]any{"code": CodeInvalidParams, "message": errMsg}}, true
		}
		comp, err := s.components.Get(p.Name)
		if err != nil {
			errMsg := fmt.Sprintf("error retrieving component: %v", err)
			return errMsg, map[string]any{"error": map[string]any{"code": CodeInvalidParams, "message": errMsg}}, true
		}
		b, _ := json.MarshalIndent(comp, "", "  ")
		return string(b), comp, false

	case "get_ecosystem":
		manifest := GetEcosystemManifest()
		b, _ := json.MarshalIndent(manifest, "", "  ")
		return string(b), manifest, false

	case "get_architecture_rules":
		rules := GetArchitectureRules()
		b, _ := json.MarshalIndent(rules, "", "  ")
		return string(b), rules, false

	case "recommend_packages":
		var p struct {
			Goal string `json:"goal"`
		}
		if len(argsRaw) > 0 {
			if err := json.Unmarshal(argsRaw, &p); err != nil {
				errMsg := fmt.Sprintf("invalid arguments: %v", err)
				return errMsg, map[string]any{"error": map[string]any{"code": CodeInvalidParams, "message": errMsg}}, true
			}
		}
		if strings.TrimSpace(p.Goal) == "" {
			errMsg := "goal argument is required"
			return errMsg, map[string]any{"error": map[string]any{"code": CodeInvalidParams, "message": errMsg}}, true
		}
		rec := RecommendPackages(p.Goal)
		b, _ := json.MarshalIndent(rec, "", "  ")
		return string(b), rec, false

	case "check_layering_rule":
		var p struct {
			From string `json:"from"`
			To   string `json:"to"`
		}
		if err := json.Unmarshal(argsRaw, &p); err != nil {
			errMsg := fmt.Sprintf("invalid arguments: %v", err)
			return errMsg, map[string]any{"error": map[string]any{"code": CodeInvalidParams, "message": errMsg}}, true
		}
		if strings.TrimSpace(p.From) == "" || strings.TrimSpace(p.To) == "" {
			errMsg := "both 'from' and 'to' arguments are required"
			return errMsg, map[string]any{"error": map[string]any{"code": CodeInvalidParams, "message": errMsg}}, true
		}
		eval := CheckLayering(p.From, p.To)
		b, _ := json.MarshalIndent(eval, "", "  ")
		return string(b), eval, false

	case "generate_migration":
		var p struct {
			TableName     string `json:"table_name"`
			MigrationName string `json:"migration_name"`
		}
		if err := json.Unmarshal(argsRaw, &p); err != nil {
			errMsg := fmt.Sprintf("invalid arguments: %v", err)
			return errMsg, map[string]any{"error": map[string]any{"code": CodeInvalidParams, "message": errMsg}}, true
		}
		if strings.TrimSpace(p.TableName) == "" {
			errMsg := "table_name argument is required"
			return errMsg, map[string]any{"error": map[string]any{"code": CodeInvalidParams, "message": errMsg}}, true
		}
		code := GenerateMigrationTemplate(p.TableName, p.MigrationName)
		res := map[string]string{
			"table_name":     p.TableName,
			"migration_name": p.MigrationName,
			"template":       code,
		}
		return code, res, false

	case "scaffold_project_config":
		var p struct {
			Template string `json:"template"`
			Kind     string `json:"kind"`
			Name     string `json:"name"`
		}
		if len(argsRaw) > 0 {
			if err := json.Unmarshal(argsRaw, &p); err != nil {
				errMsg := fmt.Sprintf("invalid arguments: %v", err)
				return errMsg, map[string]any{"error": map[string]any{"code": CodeInvalidParams, "message": errMsg}}, true
			}
		}
		tmpl := p.Template
		if tmpl == "" {
			tmpl = p.Kind
		}
		yamlDoc := ScaffoldKrewireYAML(tmpl, p.Name)
		res := map[string]string{
			"project_name": p.Name,
			"workload":     tmpl,
			"content":      yamlDoc,
		}
		return yamlDoc, res, false

	case "get_cli_commands":
		cmds := GetCLICommands()
		b, _ := json.MarshalIndent(cmds, "", "  ")
		return string(b), cmds, false

	default:
		errMsg := fmt.Sprintf("unknown tool: %s", name)
		return errMsg, map[string]any{"error": map[string]any{"code": CodeMethodNotFound, "message": errMsg}}, true
	}
}
