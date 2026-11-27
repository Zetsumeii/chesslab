package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sfEngine = `
[[engines]]
id = "sf"
path = "stockfish"
enabled = true
arrow_color = "#15781b"
limit_type = "depth"
limit_value = 20
`

func TestLoadConfig(t *testing.T) {
	tests := []struct {
		name    string
		content string
		wantErr string
	}{
		{"empty file uses defaults", "", ""},
		{"engine", sfEngine, ""},
		{"localhost", "[server]\naddr = \"localhost:9000\"\n", ""},
		{"ipv6 loopback", "[server]\naddr = \"[::1]:9000\"\n", ""},
		{"public addr", "[server]\naddr = \"0.0.0.0:8080\"\n", "loopback"},
		{"no port", "[server]\naddr = \"127.0.0.1\"\n", "server.addr"},
		{"unknown key", "[server]\nadr = \"127.0.0.1:1\"\n", "unknown keys: server.adr"},
		{"duplicate engine", sfEngine + sfEngine, "duplicate id"},
		{"invalid engine", "[[engines]]\nid = \"x\"\n", "engines[0] (x)"},
		{"syntax error", "[server", "read config"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(p, []byte(tt.content), 0o644); err != nil {
				t.Fatal(err)
			}
			cfg, found, err := loadConfig(p)
			if !found {
				t.Error("found = false, want true")
			}
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Database.Path == "" || cfg.Server.Addr == "" {
				t.Errorf("defaults lost: %+v", cfg)
			}
		})
	}
}

func TestLoadConfigMissingFile(t *testing.T) {
	cfg, found, err := loadConfig(filepath.Join(t.TempDir(), "nope.toml"))
	if err != nil || found {
		t.Fatalf("found = %v, err = %v; want false, nil", found, err)
	}
	if cfg.Server.Addr != "127.0.0.1:8080" {
		t.Errorf("Addr = %q", cfg.Server.Addr)
	}
}

func TestExampleConfigIsValid(t *testing.T) {
	cfg, found, err := loadConfig(filepath.Join("..", "..", "config.example.toml"))
	if err != nil || !found {
		t.Fatalf("config.example.toml: found = %v, err = %v", found, err)
	}
	if len(cfg.Engines) == 0 {
		t.Error("config.example.toml declares no engines")
	}
}
