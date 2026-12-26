package config

import "testing"

func TestDefaultsAndEnvOverride(t *testing.T) {
	t.Setenv("KREWIRE_ADDR", ":9090")
	t.Setenv("KREWIRE_ENV", "staging")

	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv: %v", err)
	}
	if cfg.Addr != ":9090" {
		t.Fatalf("Addr = %q, want :9090", cfg.Addr)
	}
	if cfg.Environment != "staging" {
		t.Fatalf("Environment = %q, want staging", cfg.Environment)
	}
}
