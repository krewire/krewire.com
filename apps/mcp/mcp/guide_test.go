package mcp

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestMCPGuide_MatchesAdvertisedSurface keeps the public EN and ID guides in
// step with tools/list, resources/list, prompts/list, the error contract, and
// the transport endpoints. A renamed or new tool fails this test until both
// guides document it.
func TestMCPGuide_MatchesAdvertisedSurface(t *testing.T) {
	srv := NewServer(createTestIndexer())
	var resources, prompts []string
	for _, r := range srv.resourceList() {
		resources = append(resources, r["uri"].(string))
	}
	for _, p := range promptList() {
		prompts = append(prompts, p["name"].(string))
	}
	categories := []string{string(ErrInvalidArguments), string(ErrNotFound), string(ErrUnavailable), string(ErrResourceLimit), string(ErrInternal)}
	endpoints := []string{"/mcp/sse", "/mcp/message", "/mcp/health", "/mcp/ready"}
	codes := []string{"-32602", "-32002", "-32601", "-32600", "-32700", "-32011", "-32012"}
	rowRe := regexp.MustCompile("(?m)^\\| `([a-z_]+)` \\|")

	for _, locale := range []string{"en", "id"} {
		path := filepath.Join("..", "..", "content", locale, "docs", "02-getting-started", "08-mcp-server.md")
		b, err := os.ReadFile(path)
		if err != nil {
			t.Skipf("guide not available: %v", err)
		}
		guide := string(b)

		documented := map[string]bool{}
		for _, m := range rowRe.FindAllStringSubmatch(guide, -1) {
			documented[m[1]] = true
		}
		for _, name := range ToolNames() {
			if !documented[name] {
				t.Errorf("[%s] tool %s has no row in the tools table", locale, name)
			}
			delete(documented, name)
		}
		for name := range documented {
			if strings.Contains(name, "_") && !strings.HasPrefix(name, "krew_") {
				t.Errorf("[%s] guide documents %s, which the server does not advertise", locale, name)
			}
		}
		for _, want := range append(append(append(append(append(resources, prompts...), categories...), endpoints...), codes...), SupportedProtocolVersions...) {
			if !strings.Contains(guide, want) {
				t.Errorf("[%s] guide does not mention %q", locale, want)
			}
		}
		lower := strings.ToLower(guide)
		for _, stale := range []string{"tf-idf", "semantic search", "pencarian semantik", "10 high-precision"} {
			if strings.Contains(lower, stale) {
				t.Errorf("[%s] guide still claims %q", locale, stale)
			}
		}
	}
}
