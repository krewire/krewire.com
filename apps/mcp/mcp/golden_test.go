package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"os"
	"testing"
)

var update = flag.Bool("update", false, "rewrite golden contract fixtures")

// contractSnapshot is the stable public surface: names, schemas, and URIs.
// Descriptions are excluded because they carry catalog provenance that
// legitimately changes when the krewire/go UI pin moves.
func contractSnapshot(t *testing.T) []byte {
	t.Helper()
	srv := NewServer(createTestIndexer())
	type tool struct {
		Name         string         `json:"name"`
		Title        string         `json:"title"`
		InputSchema  map[string]any `json:"inputSchema"`
		OutputSchema map[string]any `json:"outputSchema"`
		Annotations  map[string]any `json:"annotations"`
	}
	var tools []tool
	for _, tl := range srv.listTools()["tools"].([]map[string]any) {
		tools = append(tools, tool{
			Name: tl["name"].(string), Title: tl["title"].(string),
			InputSchema: tl["inputSchema"].(map[string]any), OutputSchema: tl["outputSchema"].(map[string]any),
			Annotations: tl["annotations"].(map[string]any),
		})
	}
	var resources []map[string]any
	for _, r := range srv.resourceList() {
		resources = append(resources, map[string]any{"uri": r["uri"], "name": r["name"], "mimeType": r["mimeType"]})
	}
	var prompts []string
	for _, p := range promptList() {
		prompts = append(prompts, p["name"].(string))
	}
	init := srv.HandleRequest(context.Background(), Request{JSONRPC: "2.0", ID: 1, Method: "initialize"}).Result.(map[string]any)
	snap := map[string]any{
		"server":             "krewire",
		"protocol_versions":  SupportedProtocolVersions,
		"capabilities":       init["capabilities"],
		"tool_error_classes": []ErrorCategory{ErrInvalidArguments, ErrNotFound, ErrUnavailable, ErrResourceLimit, ErrInternal},
		"tools":              tools,
		"resources":          resources,
		"prompts":            prompts,
	}
	b, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(b, '\n')
}

// TestGoldenContract fails when the advertised surface changes without the
// golden file being reviewed. Regenerate: go test ./mcp/ -run TestGoldenContract -update
func TestGoldenContract(t *testing.T) {
	const path = "testdata/contract/catalog.json"
	got := contractSnapshot(t)
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("advertised MCP contract changed; review and regenerate %s with -update", path)
	}
}
