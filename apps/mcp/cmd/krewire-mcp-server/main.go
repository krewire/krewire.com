// Command krewire-mcp-server runs the public Krewire documentation MCP server.
//
// Documentation is a mandatory dependency: startup fails when the content
// directory is missing, cannot be indexed completely, or holds no documents.
// Degraded operation (partial, empty, or missing index) must be enabled
// explicitly with -allow-degraded or KREWIRE_MCP_ALLOW_DEGRADED=1; the server
// then reports "degraded" on /mcp/health and 503 on /mcp/ready.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/krewire/krewire.com/apps/mcp/mcp"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr, nil); err != nil {
		fmt.Fprintf(os.Stderr, "krewire-mcp-server: %v\n", err)
		os.Exit(1)
	}
}

// config holds the parsed command-line configuration.
type config struct {
	port          string
	host          string
	docsDir       string
	stdio         bool
	version       bool
	allowDegraded bool
	minDocs       int
	limits        mcp.HTTPLimits
}

func parseFlags(args []string, stderr io.Writer) (config, error) {
	var c config
	fs := flag.NewFlagSet("krewire-mcp-server", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&c.port, "port", "8088", "HTTP port for SSE and JSON-RPC endpoints")
	fs.StringVar(&c.host, "host", "0.0.0.0", "Host address to bind HTTP server")
	fs.StringVar(&c.docsDir, "docs", "", "Path to content directory (default: auto-detected 'content')")
	fs.BoolVar(&c.stdio, "stdio", false, "Run in stdio mode for local IDEs (Cursor, Claude, Antigravity)")
	fs.BoolVar(&c.version, "version", false, "Print version and exit")
	fs.BoolVar(&c.allowDegraded, "allow-degraded", os.Getenv("KREWIRE_MCP_ALLOW_DEGRADED") == "1",
		"Start even when the documentation index is missing, empty, or partial (reported as degraded)")
	fs.IntVar(&c.minDocs, "min-docs", 1, "Minimum number of indexed documents required for readiness at startup")
	def := mcp.DefaultHTTPLimits()
	fs.IntVar(&c.limits.MaxSessions, "max-sessions", def.MaxSessions, "Maximum concurrent SSE sessions")
	fs.IntVar(&c.limits.SessionQueue, "session-queue", def.SessionQueue, "Maximum queued responses per SSE session")
	fs.DurationVar(&c.limits.EnqueueTimeout, "enqueue-timeout", def.EnqueueTimeout, "Maximum wait for a full session queue before answering 503")
	fs.DurationVar(&c.limits.SessionIdleTimeout, "session-idle-timeout", def.SessionIdleTimeout, "Close SSE sessions idle for longer than this (0 disables)")
	fs.Int64Var(&c.limits.MaxBodyBytes, "max-body-bytes", def.MaxBodyBytes, "Maximum JSON-RPC request body size in bytes")
	c.limits.KeepAlive = def.KeepAlive
	if err := fs.Parse(args); err != nil {
		return c, err
	}
	return c, nil
}

// run starts the server and blocks until ctx is cancelled or a fatal error occurs.
// When ready is non-nil it receives the bound HTTP address once listening.
func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, ready chan<- string) error {
	cfg, err := parseFlags(args, stderr)
	if err != nil {
		return err
	}
	logger := log.New(stderr, "", log.LstdFlags)

	if cfg.version {
		fmt.Fprintf(stdout, "krewire-mcp-server version %s (protocol %s)\n", mcp.ServerVersion, mcp.ProtocolVersion)
		return nil
	}

	docs, err := loadDocs(cfg, logger)
	if err != nil {
		return err
	}
	srv := mcp.NewServer(docs)
	if secCfg := mcp.SecurityConfigFromEnv(); secCfg != nil {
		srv.SetSecurity(secCfg)
	}

	if cfg.stdio {
		return mcp.NewStdioTransport(srv, stdin, stdout).Serve(ctx)
	}

	mux := http.NewServeMux()
	httpTransport := mcp.NewHTTPTransportWithLimits(srv, cfg.limits)
	httpTransport.Mount(mux, "/mcp")
	newAgenciesRelay(agenciesRelayConfig{
		dashAPIURL: os.Getenv("DASH_API_URL"),
		apiKey:     os.Getenv("KREWIRE_API_KEY"),
	}).Mount(mux)
	newSiteConfigRelay(os.Getenv("DASH_API_URL"), os.Getenv("KREWIRE_API_KEY")).Mount(mux)

	ln, err := net.Listen("tcp", net.JoinHostPort(cfg.host, cfg.port))
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	addr := ln.Addr().String()
	httpServer := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	// Close SSE sessions first so Shutdown does not wait on long-lived streams.
	httpServer.RegisterOnShutdown(httpTransport.Close)

	errCh := make(chan error, 1)
	go func() { errCh <- httpServer.Serve(ln) }()

	logger.Printf("Krewire MCP Server v%s listening on http://%s", mcp.ServerVersion, addr)
	logger.Printf("  MCP endpoint:     http://%s/mcp  (POST JSON-RPC, GET SSE)", addr)
	logger.Printf("  Health endpoint:  http://%s/mcp/health (liveness)", addr)
	logger.Printf("  Ready endpoint:   http://%s/mcp/ready (readiness)", addr)
	logger.Printf("  Legacy aliases:   http://%s/mcp/sse, http://%s/mcp/message", addr, addr)
	if ready != nil {
		ready <- addr
	}

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("http server: %w", err)
		}
		return nil
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	return nil
}

// loadDocs applies the documentation readiness policy. Log lines and errors name
// the configured flag value only, never auto-discovered absolute paths.
func loadDocs(cfg config, logger *log.Logger) (*mcp.DocIndexer, error) {
	docsDir := resolveDocsDir(cfg.docsDir)
	if docsDir == "" {
		if !cfg.allowDegraded {
			return nil, fmt.Errorf("documentation content directory not found (set -docs, or -allow-degraded to start without documentation)")
		}
		logger.Printf("warning: content directory not found; starting DEGRADED with a missing documentation index")
		idx, _ := mcp.NewDocIndexer(nil)
		return idx, nil
	}

	idx, err := mcp.NewDocIndexer(os.DirFS(docsDir))
	info := idx.Info()
	switch {
	case err != nil && !cfg.allowDegraded:
		return nil, fmt.Errorf("documentation index failed (%d of %d documents unreadable): %w", info.DocumentsFailed, info.DocumentsExpected, err)
	case err != nil:
		logger.Printf("warning: documentation index is partial (%d of %d documents unreadable); starting DEGRADED", info.DocumentsFailed, info.DocumentsExpected)
	case info.DocumentsIndexed < cfg.minDocs && !cfg.allowDegraded:
		return nil, fmt.Errorf("documentation index holds %d documents, below the required minimum of %d", info.DocumentsIndexed, cfg.minDocs)
	case info.DocumentsIndexed < cfg.minDocs:
		logger.Printf("warning: documentation index holds %d documents (minimum %d); starting DEGRADED", info.DocumentsIndexed, cfg.minDocs)
	default:
		logger.Printf("indexed %d documentation documents (%v, digest %s)", info.DocumentsIndexed, info.Locales, info.ContentDigest)
	}
	return idx, nil
}

func resolveDocsDir(explicit string) string {
	if explicit != "" {
		if st, err := os.Stat(explicit); err == nil && st.IsDir() {
			return explicit
		}
		return ""
	}

	candidates := []string{
		"content",
		"../content",
		"../../content",
		"/usr/share/nginx/html/content",
		"/app/content",
	}
	for _, cand := range candidates {
		abs, err := filepath.Abs(cand)
		if err == nil {
			if st, err := os.Stat(abs); err == nil && st.IsDir() {
				return abs
			}
		}
	}
	return ""
}
