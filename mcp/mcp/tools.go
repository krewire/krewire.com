package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
)

// Tool result DTOs. Field names and types are stable contracts; description,
// excerpt and template text are descriptive metadata that may change.

// SearchDocsResult is the structured result of search_docs.
type SearchDocsResult struct {
	Query       string         `json:"query"`
	Locale      string         `json:"locale"`
	Limit       int            `json:"limit"`
	Count       int            `json:"count"`
	Retrieval   string         `json:"retrieval"`
	IndexStatus IndexReadiness `json:"index_status"`
	Results     []SearchResult `json:"results"`
}

// ListDocsResult is the structured result of list_docs.
type ListDocsResult struct {
	Locale      string         `json:"locale"`
	Count       int            `json:"count"`
	IndexStatus IndexReadiness `json:"index_status"`
	Documents   []DocSummary   `json:"documents"`
}

// ListComponentsResult is the structured result of list_components.
type ListComponentsResult struct {
	Category   string            `json:"category"`
	Count      int               `json:"count"`
	Total      int               `json:"total"`
	Categories []string          `json:"categories"`
	Catalog    CatalogInfo       `json:"catalog"`
	Components []ComponentDetail `json:"components"`
}

// ArchitectureRulesResult is the structured result of get_architecture_rules.
type ArchitectureRulesResult struct {
	Count int                `json:"count"`
	Rules []ArchitectureRule `json:"rules"`
}

// CLICommandsResult is the structured result of get_cli_commands.
type CLICommandsResult struct {
	Count    int              `json:"count"`
	Commands []CLICommandInfo `json:"commands"`
}

// MigrationResult is the structured result of generate_migration.
type MigrationResult struct {
	TableName     string `json:"table_name"`
	MigrationName string `json:"migration_name"`
	Template      string `json:"template"`
}

// ScaffoldResult is the structured result of scaffold_project_config.
type ScaffoldResult struct {
	ProjectName string `json:"project_name"`
	Workload    string `json:"workload"`
	Content     string `json:"content"`
}

// toolOutput is what a tool handler returns on success: the typed structured
// result and the legacy text payload kept for clients that read text content.
type toolOutput struct {
	structured any
	text       string // when empty, the structured result is serialized as JSON
}

type toolHandler func(ctx context.Context, s *Server, args json.RawMessage) (toolOutput, *ToolError)

type toolDef struct {
	name        string
	title       string
	description func(s *Server) string
	input       map[string]any
	output      reflect.Type
	handler     toolHandler
}

func strProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

func objSchema(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func staticDesc(d string) func(*Server) string { return func(*Server) string { return d } }

const localeDesc = "Language code: 'en' (English) or 'id' (Indonesian); default 'en'"

// toolRegistry is the single source of truth for tools/list and tools/call.
var toolRegistry = []toolDef{
	{
		name:  "search_docs",
		title: "Search documentation",
		description: staticDesc(fmt.Sprintf("Lexical keyword search over the official Krewire documentation (exact phrases, field-weighted title/tags/description/body). "+
			"Returns metadata and a bounded excerpt (max %d characters) per result, never full documents; call get_doc for content.", MaxExcerptRunes)),
		input: objSchema(map[string]any{
			"query":  strProp("Search keywords or a \"quoted phrase\" (e.g. 'orm postgres', '\"zero config\"')"),
			"locale": strProp("Language code: 'en', 'id', or 'all'; default 'en'"),
			"limit":  map[string]any{"type": "integer", "minimum": 1, "maximum": MaxSearchLimit, "description": fmt.Sprintf("Maximum results (1-%d, default %d)", MaxSearchLimit, DefaultSearchLimit)},
		}, "query"),
		output:  reflect.TypeOf(SearchDocsResult{}),
		handler: toolSearchDocs,
	},
	{
		name:        "get_doc",
		title:       "Get documentation page",
		description: staticDesc("Retrieve the full Markdown content of one documentation page by the path or clean_path returned by list_docs or search_docs."),
		input: objSchema(map[string]any{
			"path":   strProp("Documentation path or clean path (e.g. '02-getting-started/01-quickstart' or 'getting-started/quickstart')"),
			"locale": strProp(localeDesc),
		}, "path"),
		output:  reflect.TypeOf(DocPage{}),
		handler: toolGetDoc,
	},
	{
		name:        "list_docs",
		title:       "List documentation pages",
		description: staticDesc("List documentation pages (path, clean_path, title, description, tags, URL) for a locale, without page bodies."),
		input: objSchema(map[string]any{
			"locale": strProp("Language code: 'en', 'id', or 'all'; default 'en'"),
		}),
		output:  reflect.TypeOf(ListDocsResult{}),
		handler: toolListDocs,
	},
	{
		name:        "list_components",
		title:       "List UI components",
		description: func(s *Server) string { return componentsSummary(s) + " Optionally filter by category." },
		input: objSchema(map[string]any{
			"category": strProp("Optional category filter (case-insensitive); the result lists all valid categories"),
		}),
		output:  reflect.TypeOf(ListComponentsResult{}),
		handler: toolListComponents,
	},
	{
		name:        "get_component",
		title:       "Get UI component",
		description: staticDesc("Get one .kiw UI component: canonical catalog metadata plus the template source, usage example, install command, and resolved dependencies."),
		input: objSchema(map[string]any{
			"name": strProp("Component name, case-insensitive (e.g. Button, Card, Modal)"),
		}, "name"),
		output:  reflect.TypeOf(ComponentDetail{}),
		handler: toolGetComponent,
	},
	{
		name:        "get_ecosystem",
		title:       "Get ecosystem manifest",
		description: staticDesc("Get the versioned Krewire ecosystem manifest: repositories, layers, lifecycle status, visibility, public package scopes, and provenance."),
		input:       objSchema(map[string]any{}),
		output:      reflect.TypeOf(EcosystemManifest{}),
		handler:     toolGetEcosystem,
	},
	{
		name:        "get_architecture_rules",
		title:       "Get architecture rules",
		description: staticDesc("Get the Krewire architecture rules (layering, Go-first CGO_ENABLED=0 binaries, SafePath, swappable hub adapters, zero-config conventions)."),
		input:       objSchema(map[string]any{}),
		output:      reflect.TypeOf(ArchitectureRulesResult{}),
		handler:     toolGetArchitectureRules,
	},
	{
		name:        "check_layering_rule",
		title:       "Check layering rule",
		description: staticDesc("Check whether a repository or package may depend on another under the Krewire layer pyramid. Unknown names are reported as not_found."),
		input: objSchema(map[string]any{
			"from": strProp("Importing repository or package (e.g. 'krew', 'krewire', 'model')"),
			"to":   strProp("Imported repository or package (e.g. 'krewire', 'cloud')"),
		}, "from", "to"),
		output:  reflect.TypeOf(LayeringEvaluation{}),
		handler: toolCheckLayering,
	},
	{
		name:        "recommend_packages",
		title:       "Recommend packages",
		description: staticDesc("Recommend Krewire Go modules, krew CLI commands, and directory layout for a project goal (app, site, book, cli, worker, service, gateway)."),
		input: objSchema(map[string]any{
			"goal": strProp("What you are building (e.g. 'fullstack web app with postgres', 'static site', 'cli tool')"),
		}, "goal"),
		output:  reflect.TypeOf(PackageRecommendation{}),
		handler: toolRecommendPackages,
	},
	{
		name:        "generate_migration",
		title:       "Generate migration",
		description: staticDesc("Generate a code-first Go database migration template for pkg.krewire.com/go/data/orm/migrate."),
		input: objSchema(map[string]any{
			"table_name":     strProp("Target table name (letters, digits, underscore; e.g. 'users', 'api_tokens')"),
			"migration_name": strProp("Migration name slug (default 'create_<table>_table')"),
		}, "table_name"),
		output:  reflect.TypeOf(MigrationResult{}),
		handler: toolGenerateMigration,
	},
	{
		name:        "scaffold_project_config",
		title:       "Scaffold project",
		description: staticDesc("Generate a zero-configuration project starter: krew new command and the directory conventions krew infers."),
		input: objSchema(map[string]any{
			"template": strProp("Workload type: " + strings.Join(workloads, ", ") + " (default site)"),
			"name":     strProp("Project name (default my-krewire-project)"),
		}),
		output:  reflect.TypeOf(ScaffoldResult{}),
		handler: toolScaffold,
	},
	{
		name:        "get_cli_commands",
		title:       "Get krew CLI commands",
		description: staticDesc("Get the krew CLI command reference with usage strings."),
		input:       objSchema(map[string]any{}),
		output:      reflect.TypeOf(CLICommandsResult{}),
		handler:     toolGetCLICommands,
	},
}

// componentsSummary describes catalog coverage, claiming completeness only
// when the parity check against the pinned krewire/go revision passes.
func componentsSummary(s *Server) string {
	info := s.components.Info()
	rev := info.UIRevision
	if len(rev) > 12 {
		rev = rev[:12]
	}
	if info.ParityVerified {
		return fmt.Sprintf("Lists all %d .kiw UI components of pkg.krewire.com/go/ui %s (krewire/go revision %s), generated from the UI source.", info.Components, info.UIVersion, rev)
	}
	return fmt.Sprintf("Lists %d .kiw UI components from pkg.krewire.com/go/ui %s; parity with the pinned krewire/go revision %s is NOT verified (%d drift findings).", info.Components, info.UIVersion, rev, len(info.Drift))
}

var workloads = []string{"app", "site", "book", "cli", "worker", "service", "gateway", "infra"}

func findTool(name string) (*toolDef, bool) {
	for i := range toolRegistry {
		if toolRegistry[i].name == name {
			return &toolRegistry[i], true
		}
	}
	return nil, false
}

// ToolNames returns the advertised tool names in registry order.
func ToolNames() []string {
	out := make([]string, len(toolRegistry))
	for i, t := range toolRegistry {
		out[i] = t.name
	}
	return out
}

func (s *Server) listTools() map[string]any {
	tools := make([]map[string]any, 0, len(toolRegistry))
	for _, t := range toolRegistry {
		tools = append(tools, map[string]any{
			"name":         t.name,
			"title":        t.title,
			"description":  t.description(s),
			"inputSchema":  t.input,
			"outputSchema": schemaOf(t.output),
			"annotations": map[string]any{
				"title":           t.title,
				"readOnlyHint":    true,
				"destructiveHint": false,
				"idempotentHint":  true,
				"openWorldHint":   false,
			},
		})
	}
	return map[string]any{"tools": tools}
}

// callTool runs a tool through the registry. Unknown tools are a protocol
// error (JSON-RPC -32602); execution failures are isError results.
func (s *Server) callTool(ctx context.Context, name string, args json.RawMessage) (result map[string]any, rpcErr *Error) {
	t, ok := findTool(name)
	if !ok {
		return nil, &Error{Code: CodeInvalidParams, Message: fmt.Sprintf("unknown tool: %q", name), Data: map[string]any{"tools": ToolNames()}}
	}
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage("{}")
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(args, &probe); err != nil {
		return toolErrorResult(invalidArgs("arguments must be a JSON object", "")), nil
	}

	out, terr := func() (out toolOutput, terr *ToolError) {
		defer func() {
			if r := recover(); r != nil {
				terr = &ToolError{Category: ErrInternal, Message: "internal error while running " + name, Retryable: true}
			}
		}()
		return t.handler(ctx, s, args)
	}()
	if terr != nil {
		return toolErrorResult(terr), nil
	}
	text := out.text
	if text == "" {
		b, _ := json.MarshalIndent(out.structured, "", "  ")
		text = string(b)
	}
	return map[string]any{
		"content":           []map[string]any{{"type": "text", "text": text}},
		"structuredContent": out.structured,
		"isError":           false,
	}, nil
}

func toolErrorResult(e *ToolError) map[string]any {
	text := fmt.Sprintf("%s: %s", e.Category, e.Message)
	if e.Hint != "" {
		text += " (" + e.Hint + ")"
	}
	return map[string]any{
		"content":           []map[string]any{{"type": "text", "text": text}},
		"structuredContent": ToolErrorResult{Error: *e},
		"isError":           true,
	}
}

// decodeArgs decodes tool arguments, reporting type mismatches as invalid_arguments.
func decodeArgs(args json.RawMessage, v any) *ToolError {
	if err := json.Unmarshal(args, v); err != nil {
		return invalidArgs("invalid arguments: "+err.Error(), "")
	}
	return nil
}

// normalizeLocale validates a locale argument.
func normalizeLocale(l string, allowAll bool) (string, *ToolError) {
	l = strings.ToLower(strings.TrimSpace(l))
	switch {
	case l == "":
		return "en", nil
	case l == "en" || l == "id":
		return l, nil
	case l == "all" && allowAll:
		return l, nil
	}
	valid := "'en' or 'id'"
	if allowAll {
		valid = "'en', 'id', or 'all'"
	}
	return "", invalidArgs(fmt.Sprintf("unsupported locale %q", l), "use "+valid)
}

// docsAvailable reports unavailable when the index holds no documents.
func (s *Server) docsAvailable() *ToolError {
	switch st := s.docs.Status(); st {
	case IndexMissing, IndexEmpty:
		return &ToolError{Category: ErrUnavailable, Message: fmt.Sprintf("documentation index is %s", st), Retryable: true,
			Hint: "the server was started without documentation; see /mcp/ready"}
	}
	return nil
}

func toolSearchDocs(_ context.Context, s *Server, args json.RawMessage) (toolOutput, *ToolError) {
	var p struct {
		Query  string `json:"query"`
		Locale string `json:"locale"`
		Limit  *int   `json:"limit"`
	}
	if e := decodeArgs(args, &p); e != nil {
		return toolOutput{}, e
	}
	if strings.TrimSpace(p.Query) == "" {
		return toolOutput{}, invalidArgs("query argument is required", "pass keywords such as 'orm migrations'")
	}
	if len([]rune(p.Query)) > MaxQueryRunes {
		return toolOutput{}, &ToolError{Category: ErrResourceLimit, Message: fmt.Sprintf("query exceeds %d characters", MaxQueryRunes)}
	}
	limit := DefaultSearchLimit
	if p.Limit != nil {
		limit = *p.Limit
		if limit < 1 {
			return toolOutput{}, invalidArgs("limit must be at least 1", "")
		}
		if limit > MaxSearchLimit {
			return toolOutput{}, &ToolError{Category: ErrResourceLimit, Message: fmt.Sprintf("limit %d exceeds the maximum of %d", limit, MaxSearchLimit)}
		}
	}
	locale, e := normalizeLocale(p.Locale, true)
	if e != nil {
		return toolOutput{}, e
	}
	if e := s.docsAvailable(); e != nil {
		return toolOutput{}, e
	}
	results := s.docs.Search(p.Query, locale, limit)
	if results == nil {
		results = []SearchResult{}
	}
	res := SearchDocsResult{Query: p.Query, Locale: locale, Limit: limit, Count: len(results),
		Retrieval: "lexical", IndexStatus: s.docs.Status(), Results: results}
	b, _ := json.MarshalIndent(results, "", "  ")
	return toolOutput{structured: res, text: string(b)}, nil
}

func toolGetDoc(_ context.Context, s *Server, args json.RawMessage) (toolOutput, *ToolError) {
	var p struct {
		Path   string `json:"path"`
		Locale string `json:"locale"`
	}
	if e := decodeArgs(args, &p); e != nil {
		return toolOutput{}, e
	}
	if strings.TrimSpace(p.Path) == "" {
		return toolOutput{}, invalidArgs("path argument is required", "use list_docs or search_docs to discover paths")
	}
	locale := ""
	if strings.TrimSpace(p.Locale) != "" {
		l, e := normalizeLocale(p.Locale, false)
		if e != nil {
			return toolOutput{}, e
		}
		locale = l
	}
	if e := s.docsAvailable(); e != nil {
		return toolOutput{}, e
	}
	page, err := s.docs.Get(p.Path, locale)
	if err != nil {
		return toolOutput{}, notFound(err.Error(), "use list_docs or search_docs to discover valid paths")
	}
	return toolOutput{structured: page}, nil
}

func toolListDocs(_ context.Context, s *Server, args json.RawMessage) (toolOutput, *ToolError) {
	var p struct {
		Locale string `json:"locale"`
	}
	if e := decodeArgs(args, &p); e != nil {
		return toolOutput{}, e
	}
	locale, e := normalizeLocale(p.Locale, true)
	if e != nil {
		return toolOutput{}, e
	}
	if e := s.docsAvailable(); e != nil {
		return toolOutput{}, e
	}
	docs := s.docs.List(locale)
	if docs == nil {
		docs = []DocSummary{}
	}
	b, _ := json.MarshalIndent(docs, "", "  ")
	return toolOutput{structured: ListDocsResult{Locale: locale, Count: len(docs), IndexStatus: s.docs.Status(), Documents: docs}, text: string(b)}, nil
}

func toolListComponents(_ context.Context, s *Server, args json.RawMessage) (toolOutput, *ToolError) {
	var p struct {
		Category string `json:"category"`
	}
	if e := decodeArgs(args, &p); e != nil {
		return toolOutput{}, e
	}
	cats := s.components.Categories()
	cat := strings.ToLower(strings.TrimSpace(p.Category))
	if cat != "" {
		known := false
		for _, c := range cats {
			if strings.EqualFold(c, cat) {
				known = true
			}
		}
		if !known {
			return toolOutput{}, invalidArgs(fmt.Sprintf("unknown category %q", p.Category), "valid categories: "+strings.Join(cats, ", "))
		}
	}
	comps := s.components.List(cat)
	b, _ := json.MarshalIndent(comps, "", "  ")
	return toolOutput{structured: ListComponentsResult{Category: cat, Count: len(comps), Total: s.components.Count(),
		Categories: cats, Catalog: s.components.Info(), Components: comps}, text: string(b)}, nil
}

func toolGetComponent(_ context.Context, s *Server, args json.RawMessage) (toolOutput, *ToolError) {
	var p struct {
		Name string `json:"name"`
	}
	if e := decodeArgs(args, &p); e != nil {
		return toolOutput{}, e
	}
	if strings.TrimSpace(p.Name) == "" {
		return toolOutput{}, invalidArgs("name argument is required", "use list_components to discover names")
	}
	comp, err := s.components.Get(p.Name)
	if err != nil {
		return toolOutput{}, notFound(err.Error(), "use list_components to discover names")
	}
	return toolOutput{structured: comp}, nil
}

func toolGetEcosystem(_ context.Context, _ *Server, _ json.RawMessage) (toolOutput, *ToolError) {
	return toolOutput{structured: PublicEcosystemManifest()}, nil
}

func toolGetArchitectureRules(_ context.Context, _ *Server, _ json.RawMessage) (toolOutput, *ToolError) {
	rules := GetArchitectureRules()
	b, _ := json.MarshalIndent(rules, "", "  ")
	return toolOutput{structured: ArchitectureRulesResult{Count: len(rules), Rules: rules}, text: string(b)}, nil
}

func toolCheckLayering(_ context.Context, _ *Server, args json.RawMessage) (toolOutput, *ToolError) {
	var p struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if e := decodeArgs(args, &p); e != nil {
		return toolOutput{}, e
	}
	p.From, p.To = strings.TrimSpace(p.From), strings.TrimSpace(p.To)
	if p.From == "" || p.To == "" {
		return toolOutput{}, invalidArgs("both 'from' and 'to' arguments are required", "")
	}
	eval, err := CheckLayering(p.From, p.To)
	if err != nil {
		return toolOutput{}, notFound(err.Error(), "use get_ecosystem to list known repositories and packages")
	}
	return toolOutput{structured: eval}, nil
}

func toolRecommendPackages(_ context.Context, _ *Server, args json.RawMessage) (toolOutput, *ToolError) {
	var p struct {
		Goal string `json:"goal"`
	}
	if e := decodeArgs(args, &p); e != nil {
		return toolOutput{}, e
	}
	if strings.TrimSpace(p.Goal) == "" {
		return toolOutput{}, invalidArgs("goal argument is required", "describe what you are building")
	}
	return toolOutput{structured: RecommendPackages(p.Goal)}, nil
}

func validIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !(r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
			return false
		}
	}
	return true
}

func toolGenerateMigration(_ context.Context, _ *Server, args json.RawMessage) (toolOutput, *ToolError) {
	var p struct {
		TableName     string `json:"table_name"`
		MigrationName string `json:"migration_name"`
	}
	if e := decodeArgs(args, &p); e != nil {
		return toolOutput{}, e
	}
	p.TableName = strings.TrimSpace(p.TableName)
	if p.TableName == "" {
		return toolOutput{}, invalidArgs("table_name argument is required", "")
	}
	if !validIdentifier(p.TableName) {
		return toolOutput{}, invalidArgs(fmt.Sprintf("table_name %q must contain only letters, digits, and underscores", p.TableName), "")
	}
	if p.MigrationName != "" && !validIdentifier(p.MigrationName) {
		return toolOutput{}, invalidArgs(fmt.Sprintf("migration_name %q must contain only letters, digits, and underscores", p.MigrationName), "")
	}
	if p.MigrationName == "" {
		p.MigrationName = "create_" + p.TableName + "_table"
	}
	code := GenerateMigrationTemplate(p.TableName, p.MigrationName)
	return toolOutput{structured: MigrationResult{TableName: p.TableName, MigrationName: p.MigrationName, Template: code}, text: code}, nil
}

func toolScaffold(_ context.Context, _ *Server, args json.RawMessage) (toolOutput, *ToolError) {
	var p struct {
		Template string `json:"template"`
		Kind     string `json:"kind"` // legacy alias of template
		Name     string `json:"name"`
	}
	if e := decodeArgs(args, &p); e != nil {
		return toolOutput{}, e
	}
	tmpl := strings.ToLower(strings.TrimSpace(p.Template))
	if tmpl == "" {
		tmpl = strings.ToLower(strings.TrimSpace(p.Kind))
	}
	if tmpl == "" {
		tmpl = "site"
	}
	known := false
	for _, w := range workloads {
		if w == tmpl {
			known = true
		}
	}
	if !known {
		return toolOutput{}, invalidArgs(fmt.Sprintf("unknown template %q", tmpl), "valid templates: "+strings.Join(workloads, ", "))
	}
	name := strings.TrimSpace(p.Name)
	if name == "" {
		name = "my-krewire-project"
	}
	if strings.ContainsAny(name, "/\\ \t\n") || strings.HasPrefix(name, ".") {
		return toolOutput{}, invalidArgs(fmt.Sprintf("name %q must be a single path segment without spaces", name), "")
	}
	doc := ScaffoldKrewireYAML(tmpl, name)
	return toolOutput{structured: ScaffoldResult{ProjectName: name, Workload: tmpl, Content: doc}, text: doc}, nil
}

func toolGetCLICommands(_ context.Context, _ *Server, _ json.RawMessage) (toolOutput, *ToolError) {
	cmds := GetCLICommands()
	b, _ := json.MarshalIndent(cmds, "", "  ")
	return toolOutput{structured: CLICommandsResult{Count: len(cmds), Commands: cmds}, text: string(b)}, nil
}
