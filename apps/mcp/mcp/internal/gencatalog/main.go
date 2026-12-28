// Command gencatalog regenerates components.lock.json from the linked
// github.com/krewire/ui/web/components module (repository krewire/ui).
// Run it through `go generate ./mcp/...`.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/krewire/krewire.com/apps/mcp/mcp"
)

func main() {
	out := flag.String("out", "components.lock.json", "output file")
	uiDir := flag.String("ui-dir", "", "krewire/ui checkout used to record the upstream git revision")
	rev := flag.String("rev", "", "explicit upstream revision (overrides -ui-dir)")
	flag.Parse()

	revision := *rev
	if revision == "" && *uiDir != "" {
		b, err := exec.Command("git", "-C", *uiDir, "rev-parse", "HEAD").Output()
		if err != nil {
			fail("resolve krewire/ui revision: %v", err)
		}
		revision = strings.TrimSpace(string(b))
		st, err := exec.Command("git", "-C", *uiDir, "status", "--porcelain", "--", "web/components").Output()
		if err != nil {
			fail("inspect krewire/ui web/components: %v", err)
		}
		if len(st) > 0 {
			fail("krewire/ui web/components has uncommitted changes; commit them before pinning")
		}
	}
	if revision == "" {
		fail("an upstream revision is required (-ui-dir or -rev)")
	}
	lock, err := mcp.BuildComponentLock(revision)
	if err != nil {
		fail("build lock: %v", err)
	}
	b, err := json.MarshalIndent(lock, "", "  ")
	if err != nil {
		fail("encode: %v", err)
	}
	if err := os.WriteFile(*out, append(b, '\n'), 0o644); err != nil {
		fail("write: %v", err)
	}
	fmt.Printf("wrote %s: %d components from krewire/ui %s (%s)\n", *out, lock.Count, lock.UIVersion, revision)
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "gencatalog: "+format+"\n", args...)
	os.Exit(1)
}
