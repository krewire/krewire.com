package config

import (
	"testing"
	"time"
)

func TestFromEnvDefaultsAndOverrides(t *testing.T) {
	t.Setenv("KREWIRE_MCP_ALLOW_DEGRADED", "1")
	t.Setenv("DASH_API_URL", "http://dash:19000")
	t.Setenv("KREWIRE_API_KEY", "secret-key")
	t.Setenv("KREWIRE_MCP_PORT", "9088")

	cfg := FromEnv()
	if cfg.Port != "9088" || cfg.Host != "0.0.0.0" {
		t.Fatalf("unexpected addr: %s:%s", cfg.Host, cfg.Port)
	}
	if !cfg.AllowDegraded || cfg.DashAPIURL != "http://dash:19000" || cfg.APIKey != "secret-key" {
		t.Fatalf("unexpected overrides: %+v", cfg)
	}
	if cfg.ReadHeaderTimeout != 10*time.Second || cfg.ShutdownTimeout != 5*time.Second {
		t.Fatalf("unexpected timeouts: read=%v shutdown=%v", cfg.ReadHeaderTimeout, cfg.ShutdownTimeout)
	}
}
