// Command gencatalog regenerates components.lock.json from the linked
// pkg.krewire.com/go/ui module (directory ui/ of krewire/go, which absorbed the
// former krewire/ui repository). Run it through `go generate ./mcp/...`.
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
	goDir := flag.String("go-dir", "", "krewire/go checkout used to record the upstream git revision")
	rev := flag.String("rev", "", "explicit upstream revision (overrides -ui-dir)")
	flag.Parse()

	revision := *rev
	if revision == "" && *goDir != "" {
		b, err := exec.Command("git", "-C", *goDir, "rev-parse", "HEAD").Output()
		if err != nil {
			fail("resolve krewire/go revision: %v", err)
		}
		revision = strings.TrimSpace(string(b))
		st, err := exec.Command("git", "-C", *goDir, "status", "--porcelain", "--", "ui").Output()
		if err != nil {
			fail("inspect krewire/go ui/: %v", err)
		}
		if len(st) > 0 {
			fail("krewire/go ui/ has uncommitted changes; commit them before pinning")
		}
	}
	if revision == "" {
		fail("an upstream revision is required (-go-dir or -rev)")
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
	fmt.Printf("wrote %s: %d components from krewire/go ui %s (%s)\n", *out, lock.Count, lock.UIVersion, revision)
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "gencatalog: "+format+"\n", args...)
	os.Exit(1)
}
