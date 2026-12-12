package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeDoc(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// startServer runs the HTTP server in the background and returns its base URL.
func startServer(t *testing.T, args ...string) (string, context.CancelFunc, <-chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan string, 1)
	done := make(chan error, 1)
	var stderr bytes.Buffer
	go func() {
		done <- run(ctx, append([]string{"-host", "127.0.0.1", "-port", "0"}, args...), nil, &bytes.Buffer{}, &stderr, ready)
	}()
	select {
	case addr := <-ready:
		return "http://" + addr, cancel, done
	case err := <-done:
		cancel()
		t.Fatalf("server exited before listening: %v (%s)", err, stderr.String())
	case <-time.After(10 * time.Second):
		cancel()
		t.Fatal("server did not start")
	}
	return "", cancel, done
}

func status(t *testing.T, url string) int {
	t.Helper()
	// No keep-alive: a pooled or speculative connection would delay Shutdown.
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	return resp.StatusCode
}

func TestStartupPolicy_FailFast(t *testing.T) {
	empty := t.TempDir()
	cases := map[string][]string{
		"missing directory": {"-docs", filepath.Join(empty, "does-not-exist")},
		"empty directory":   {"-docs", empty},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			err := run(context.Background(), append([]string{"-host", "127.0.0.1", "-port", "0"}, args...), nil, &bytes.Buffer{}, &bytes.Buffer{}, nil)
			if err == nil {
				t.Fatal("expected startup to fail without a usable documentation index")
			}
			if strings.Contains(err.Error(), empty) {
				t.Errorf("error leaks filesystem path: %v", err)
			}
		})
	}
}

func TestStartupPolicy_DegradedIsExplicit(t *testing.T) {
	base, cancel, done := startServer(t, "-docs", filepath.Join(t.TempDir(), "missing"), "-allow-degraded")
	if got := status(t, base+"/mcp/health"); got != http.StatusOK {
		t.Errorf("liveness = %d, want 200", got)
	}
	if got := status(t, base+"/mcp/ready"); got != http.StatusServiceUnavailable {
		t.Errorf("readiness = %d, want 503", got)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("shutdown: %v", err)
	}
}

func TestStartupPolicy_ValidIndexIsReady(t *testing.T) {
	dir := t.TempDir()
	writeDoc(t, dir, "en/docs/00-index.md", "---\ntitle: Home\n---\nWelcome to the Krewire documentation portal.")
	writeDoc(t, dir, "id/docs/00-index.md", "---\ntitle: Beranda\n---\nSelamat datang di portal dokumentasi Krewire.")
	base, cancel, done := startServer(t, "-docs", dir)
	if got := status(t, base+"/mcp/ready"); got != http.StatusOK {
		t.Errorf("readiness = %d, want 200", got)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("shutdown: %v", err)
	}
}

func TestVersionFlag(t *testing.T) {
	var out bytes.Buffer
	if err := run(context.Background(), []string{"-version"}, nil, &out, &bytes.Buffer{}, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "krewire-mcp-server version") {
		t.Fatalf("unexpected version output %q", out.String())
	}
}

func TestShutdownWithOpenSSESession(t *testing.T) {
	dir := t.TempDir()
	writeDoc(t, dir, "en/docs/00-index.md", "---\ntitle: Home\n---\nWelcome to the Krewire documentation portal.")
	base, cancel, done := startServer(t, "-docs", dir, "-session-idle-timeout", "0")
	resp, err := http.Get(base + "/mcp/sse")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("SSE = %d", resp.StatusCode)
	}
	start := time.Now()
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("shutdown with open SSE stream: %v", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("shutdown waited %s on an open SSE stream", d)
	}
}
