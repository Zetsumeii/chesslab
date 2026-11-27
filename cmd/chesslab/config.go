package main

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/Zetsumeii/chesslab/internal/engine"
)

// Config is the content of config.toml.
type Config struct {
	Server struct {
		Addr string `toml:"addr"`
	} `toml:"server"`
	Database struct {
		Path string `toml:"path"`
	} `toml:"database"`
	Engines []engine.Def `toml:"engines"`
}

func defaultConfig() Config {
	var c Config
	c.Server.Addr = "127.0.0.1:8080"
	c.Database.Path = "chesslab.db"
	return c
}

// loadConfig reads path on top of the defaults. A missing file is not an
// error: found reports whether it existed.
func loadConfig(path string) (cfg Config, found bool, err error) {
	cfg = defaultConfig()
	md, err := toml.DecodeFile(path, &cfg)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, false, cfg.validate()
	}
	if err != nil {
		return cfg, true, fmt.Errorf("read config %s: %w", path, err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		keys := make([]string, len(undecoded))
		for i, k := range undecoded {
			keys[i] = k.String()
		}
		return cfg, true, fmt.Errorf("config %s: unknown keys: %s", path, strings.Join(keys, ", "))
	}
	if err := cfg.validate(); err != nil {
		return cfg, true, fmt.Errorf("config %s: %w", path, err)
	}
	return cfg, true, nil
}

func (c *Config) validate() error {
	host, _, err := net.SplitHostPort(c.Server.Addr)
	if err != nil {
		return fmt.Errorf("server.addr %q: %w", c.Server.Addr, err)
	}
	// No auth: refuse to listen on anything but loopback.
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return fmt.Errorf("server.addr %q: must be a loopback address (e.g. 127.0.0.1)", c.Server.Addr)
	}
	if c.Database.Path == "" {
		return errors.New("database.path is required")
	}
	seen := make(map[string]bool, len(c.Engines))
	for i := range c.Engines {
		e := &c.Engines[i]
		e.Normalize()
		if err := e.Validate(); err != nil {
			return fmt.Errorf("engines[%d] (%s): %w", i, e.ID, err)
		}
		if seen[e.ID] {
			return fmt.Errorf("engines[%d]: duplicate id %q", i, e.ID)
		}
		seen[e.ID] = true
	}
	return nil
}
