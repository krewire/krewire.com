package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// ServerConfig holds runtime settings for krewire-mcp-server.
type ServerConfig struct {
	Host              string
	Port              string
	DocsDir           string
	AllowDegraded     bool
	MinDocs           int
	DashAPIURL        string
	APIKey            string
	ReadHeaderTimeout time.Duration
	ShutdownTimeout   time.Duration
}

// Defaults returns baseline settings for krewire-mcp-server.
func Defaults() ServerConfig {
	return ServerConfig{
		Host:              "0.0.0.0",
		Port:              "8088",
		MinDocs:           1,
		ReadHeaderTimeout: 10 * time.Second,
		ShutdownTimeout:   5 * time.Second,
	}
}

// FromEnv merges Defaults with environment overrides.
func FromEnv() ServerConfig {
	cfg := Defaults()
	if v := strings.TrimSpace(os.Getenv("KREWIRE_MCP_HOST")); v != "" {
		cfg.Host = v
	}
	if v := strings.TrimSpace(os.Getenv("KREWIRE_MCP_PORT")); v != "" {
		cfg.Port = v
	}
	if v := strings.TrimSpace(os.Getenv("KREWIRE_MCP_DOCS_DIR")); v != "" {
		cfg.DocsDir = v
	}
	if os.Getenv("KREWIRE_MCP_ALLOW_DEGRADED") == "1" {
		cfg.AllowDegraded = true
	}
	if v := strings.TrimSpace(os.Getenv("KREWIRE_MCP_MIN_DOCS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			cfg.MinDocs = n
		}
	}
	cfg.DashAPIURL = strings.TrimSpace(os.Getenv("DASH_API_URL"))
	cfg.APIKey = strings.TrimSpace(os.Getenv("KREWIRE_API_KEY"))
	return cfg
}
