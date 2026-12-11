package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// callToolRPC runs tools/call through the public dispatch path and decodes the
// result exactly as a client would see it on the wire.
func callToolRPC(t *testing.T, srv *Server, name string, args string) (map[string]any, *Error) {
	t.Helper()
	params := fmt.Sprintf(`{"name":%q,"arguments":%s}`, name, args)
	resp := srv.HandleRequest(context.Background(), Request{JSONRPC: "2.0", ID: 1, Method: "tools/call", Params: json.RawMessage(params)})
	if resp == nil {
		t.Fatalf("%s: nil response", name)
	}
	if resp.Error != nil {
		return nil, resp.Error
	}
	b, err := json.Marshal(resp.Result)
	if err != nil {
		t.Fatalf("%s: marshal: %v", name, err)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("%s: unmarshal: %v", name, err)
	}
	return out, nil
}

// validate checks a decoded JSON value against the schema subset emitted by schemaOf.
func validate(path string, v any, schema map[string]any) error {
	switch schema["type"] {
	case "object":
		m, ok := v.(map[string]any)
		if !ok {
			return fmt.Errorf("%s: want object, got %T", path, v)
		}
		if req, ok := schema["required"].([]any); ok {
			for _, r := range req {
				if _, ok := m[r.(string)]; !ok {
					return fmt.Errorf("%s: missing required %q", path, r)
				}
			}
		}
		props, _ := schema["properties"].(map[string]any)
		for k, val := range m {
			if ps, ok := props[k].(map[string]any); ok {
				if err := validate(path+"."+k, val, ps); err != nil {
					return err
				}
			} else if ap, ok := schema["additionalProperties"].(map[string]any); ok {
				if err := validate(path+"."+k, val, ap); err != nil {
					return err
				}
			} else if props != nil {
				return fmt.Errorf("%s: undeclared property %q", path, k)
			}
		}
	case "array":
		arr, ok := v.([]any)
		if !ok {
			return fmt.Errorf("%s: want array, got %T", path, v)
		}
		items, _ := schema["items"].(map[string]any)
		for i, it := range arr {
			if err := validate(fmt.Sprintf("%s[%d]", path, i), it, items); err != nil {
				return err
			}
		}
	case "string":
		if _, ok := v.(string); !ok {
			return fmt.Errorf("%s: want string, got %T", path, v)
		}
	case "integer", "number":
		if _, ok := v.(float64); !ok {
			return fmt.Errorf("%s: want number, got %T", path, v)
		}
	case "boolean":
		if _, ok := v.(bool); !ok {
			return fmt.Errorf("%s: want boolean, got %T", path, v)
		}
	}
	return nil
}

func listedTools(t *testing.T, srv *Server) map[string]map[string]any {
	t.Helper()
	resp := srv.HandleRequest(context.Background(), Request{JSONRPC: "2.0", ID: 1, Method: "tools/list"})
	b, _ := json.Marshal(resp.Result)
	var out struct {
		Tools []map[string]any `json:"tools"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	m := map[string]map[string]any{}
	for _, tool := range out.Tools {
		m[tool["name"].(string)] = tool
	}
	return m
}

// positiveCalls holds one valid call per advertised tool.
var positiveCalls = map[string]string{
	"search_docs":             `{"query":"krewire","locale":"en","limit":3}`,
	"get_doc":                 `{"path":"getting-started/quickstart"}`,
	"list_docs":               `{"locale":"en"}`,
	"list_components":         `{"category":"layout"}`,
	"get_component":           `{"name":"button"}`,
	"get_ecosystem":           `{}`,
	"get_architecture_rules":  `{}`,
	"check_layering_rule":     `{"from":"krew","to":"krewire"}`,
	"recommend_packages":      `{"goal":"static site"}`,
	"generate_migration":      `{"table_name":"users"}`,
	"scaffold_project_config": `{"template":"book","name":"handbook"}`,
	"get_cli_commands":        `{}`,
}

func TestContract_EveryToolHasSchemasAndValidStructuredOutput(t *testing.T) {
	srv := NewServer(createTestIndexer())
	tools := listedTools(t, srv)
	if len(tools) != len(positiveCalls) {
		t.Fatalf("advertised %d tools, contract covers %d", len(tools), len(positiveCalls))
	}
	for name, tool := range tools {
		args, ok := positiveCalls[name]
		if !ok {
			t.Errorf("tool %s has no contract test", name)
			continue
		}
		in, _ := tool["inputSchema"].(map[string]any)
		out, _ := tool["outputSchema"].(map[string]any)
		if in["type"] != "object" || out["type"] != "object" {
			t.Errorf("%s: input/output schemas must be objects", name)
		}
		if ann, _ := tool["annotations"].(map[string]any); ann["readOnlyHint"] != true {
			t.Errorf("%s: missing readOnlyHint annotation", name)
		}
		res, rpcErr := callToolRPC(t, srv, name, args)
		if rpcErr != nil {
			t.Errorf("%s: rpc error %v", name, rpcErr)
			continue
		}
		if res["isError"] != false {
			t.Errorf("%s: isError = %v (%v)", name, res["isError"], res["content"])
			continue
		}
		if err := validate(name, res["structuredContent"], out); err != nil {
			t.Errorf("structuredContent violates outputSchema: %v", err)
		}
		content, _ := res["content"].([]any)
		if len(content) != 1 || content[0].(map[string]any)["text"] == "" {
			t.Errorf("%s: missing text fallback", name)
		}
	}
}

func TestContract_ErrorCategories(t *testing.T) {
	srv := NewServer(createTestIndexer())
	cases := []struct {
		tool, args string
		want       ErrorCategory
	}{
		{"search_docs", `{}`, ErrInvalidArguments},
		{"search_docs", `{"query":5}`, ErrInvalidArguments},
		{"search_docs", `{"query":"x","locale":"fr"}`, ErrInvalidArguments},
		{"search_docs", `{"query":"x","limit":0}`, ErrInvalidArguments},
		{"search_docs", `{"query":"x","limit":500}`, ErrResourceLimit},
		{"search_docs", `{"query":"` + strings.Repeat("a", MaxQueryRunes+1) + `"}`, ErrResourceLimit},
		{"get_doc", `{}`, ErrInvalidArguments},
		{"get_doc", `{"path":"does/not/exist"}`, ErrNotFound},
		{"get_doc", `{"path":"index","locale":"xx"}`, ErrInvalidArguments},
		{"list_docs", `{"locale":"de"}`, ErrInvalidArguments},
		{"list_docs", `[]`, ErrInvalidArguments},
		{"list_components", `{"category":"nope"}`, ErrInvalidArguments},
		{"get_component", `{}`, ErrInvalidArguments},
		{"get_component", `{"name":"NoSuchWidget"}`, ErrNotFound},
		{"check_layering_rule", `{"from":"krew"}`, ErrInvalidArguments},
		{"check_layering_rule", `{"from":"krew","to":"left-pad"}`, ErrNotFound},
		{"recommend_packages", `{}`, ErrInvalidArguments},
		{"generate_migration", `{}`, ErrInvalidArguments},
		{"generate_migration", `{"table_name":"users; DROP TABLE x"}`, ErrInvalidArguments},
		{"scaffold_project_config", `{"template":"spaceship"}`, ErrInvalidArguments},
		{"scaffold_project_config", `{"name":"../escape"}`, ErrInvalidArguments},
	}
	for _, tc := range cases {
		res, rpcErr := callToolRPC(t, srv, tc.tool, tc.args)
		if rpcErr != nil {
			t.Errorf("%s %s: unexpected rpc error %v", tc.tool, tc.args, rpcErr)
			continue
		}
		if res["isError"] != true {
			t.Errorf("%s %s: isError = %v, want true", tc.tool, tc.args, res["isError"])
			continue
		}
		sc, _ := res["structuredContent"].(map[string]any)
		e, _ := sc["error"].(map[string]any)
		if e["category"] != string(tc.want) || e["message"] == "" {
			t.Errorf("%s %s: error = %v, want category %s", tc.tool, tc.args, e, tc.want)
		}
		text := res["content"].([]any)[0].(map[string]any)["text"].(string)
		if !strings.HasPrefix(text, string(tc.want)+":") {
			t.Errorf("%s: text fallback %q does not state the category", tc.tool, text)
		}
	}
}

func TestContract_EmptyResultIsNotAnError(t *testing.T) {
	srv := NewServer(createTestIndexer())
	res, _ := callToolRPC(t, srv, "search_docs", `{"query":"zzqqxxyy"}`)
	if res["isError"] != false {
		t.Fatalf("no-match search must succeed: %v", res)
	}
	sc := res["structuredContent"].(map[string]any)
	if sc["count"] != float64(0) {
		t.Fatalf("count = %v", sc["count"])
	}
	if arr, ok := sc["results"].([]any); !ok || len(arr) != 0 {
		t.Fatalf("results must be an empty array, got %#v", sc["results"])
	}
	// Legacy text fallback stays a JSON array for existing clients.
	if text := res["content"].([]any)[0].(map[string]any)["text"]; text != "[]" {
		t.Fatalf("text fallback = %v, want []", text)
	}
}

func TestContract_DocsUnavailableIsExplicit(t *testing.T) {
	empty, _ := NewDocIndexer(nil)
	srv := NewServer(empty)
	for _, call := range []struct{ tool, args string }{
		{"search_docs", `{"query":"krewire"}`},
		{"get_doc", `{"path":"index"}`},
		{"list_docs", `{}`},
	} {
		res, _ := callToolRPC(t, srv, call.tool, call.args)
		sc, _ := res["structuredContent"].(map[string]any)
		e, _ := sc["error"].(map[string]any)
		if res["isError"] != true || e["category"] != string(ErrUnavailable) || e["retryable"] != true {
			t.Errorf("%s on missing index: %v", call.tool, res)
		}
	}
}

func TestContract_ProtocolErrors(t *testing.T) {
	srv := NewServer(createTestIndexer())
	if _, rpcErr := callToolRPC(t, srv, "no_such_tool", `{}`); rpcErr == nil || rpcErr.Code != CodeInvalidParams {
		t.Fatalf("unknown tool: %v, want JSON-RPC %d", rpcErr, CodeInvalidParams)
	}
	resp := srv.HandleRequest(context.Background(), Request{JSONRPC: "2.0", ID: 2, Method: "resources/read", Params: json.RawMessage(`{"uri":"krewire://nope"}`)})
	if resp.Error == nil || resp.Error.Code != CodeResourceNotFound {
		t.Fatalf("unknown resource: %+v", resp.Error)
	}
	resp = srv.HandleRequest(context.Background(), Request{JSONRPC: "1.0", ID: 3, Method: "ping"})
	if resp.Error == nil || resp.Error.Code != CodeInvalidRequest {
		t.Fatalf("bad jsonrpc version: %+v", resp.Error)
	}
}

func TestContract_ProtocolNegotiation(t *testing.T) {
	srv := NewServer(createTestIndexer())
	for requested, want := range map[string]string{
		"2024-11-05": "2024-11-05",
		"2025-03-26": "2025-03-26",
		"2025-06-18": "2025-06-18",
		"1999-01-01": ProtocolVersion,
		"":           ProtocolVersion,
	} {
		params := fmt.Sprintf(`{"protocolVersion":%q,"capabilities":{},"clientInfo":{"name":"t","version":"1"}}`, requested)
		resp := srv.HandleRequest(context.Background(), Request{JSONRPC: "2.0", ID: 1, Method: "initialize", Params: json.RawMessage(params)})
		got := resp.Result.(map[string]any)["protocolVersion"]
		if got != want {
			t.Errorf("requested %q: negotiated %v, want %s", requested, got, want)
		}
	}
}
