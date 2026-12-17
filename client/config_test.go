package client

import (
	"path/filepath"
	"testing"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestResolveBoardPrecedence(t *testing.T) {
	cfg := &Config{Board: "tc-from-config"}
	e := env(map[string]string{"IMP_BOARD": "tc-from-env"})

	got, err := ResolveBoard("tc-from-flag", e, cfg)
	if err != nil || got != "tc-from-flag" {
		t.Fatalf("flag: got %q, %v", got, err)
	}
	got, err = ResolveBoard("", e, cfg)
	if err != nil || got != "tc-from-env" {
		t.Fatalf("env: got %q, %v", got, err)
	}
	got, err = ResolveBoard("", env(nil), cfg)
	if err != nil || got != "tc-from-config" {
		t.Fatalf("config: got %q, %v", got, err)
	}
	if _, err := ResolveBoard("", env(nil), &Config{}); err == nil {
		t.Fatal("expected error with no board configured")
	}
}

func TestResolveAgentPrecedence(t *testing.T) {
	cfg := &Config{Agent: "config-agent"}
	e := env(map[string]string{"IMP_AGENT": "env-agent"})

	if got := ResolveAgent("flag-agent", e, cfg, "host"); got != "flag-agent" {
		t.Errorf("flag agent = %q", got)
	}
	if got := ResolveAgent("", e, cfg, "host"); got != "env-agent" {
		t.Errorf("env agent = %q", got)
	}
	if got := ResolveAgent("", env(nil), cfg, "host"); got != "config-agent" {
		t.Errorf("config agent = %q", got)
	}
	if got := ResolveAgent("", env(nil), &Config{}, "host"); got != "host" {
		t.Errorf("hostname agent = %q", got)
	}
}

func TestConfigFileRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.json")
	cfg, err := LoadConfigFile(path)
	if err != nil {
		t.Fatalf("load missing: %v", err)
	}
	if cfg.Board != "" || cfg.Agent != "" {
		t.Fatalf("missing config = %+v", cfg)
	}
	cfg.Board = "tc-abc"
	cfg.Agent = "alice"
	cfg.Cursors = map[string]int{"tc-abc": 7}
	if err := SaveConfigFile(path, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := LoadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Board != "tc-abc" || got.Agent != "alice" || got.Cursors["tc-abc"] != 7 {
		t.Fatalf("reloaded config = %+v", got)
	}
}
