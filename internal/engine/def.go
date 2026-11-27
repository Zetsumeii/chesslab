// Package engine holds engine definitions, the engine registry and the
// lifecycle of engine processes.
package engine

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"strings"
)

// LimitType is the kind of search limit sent with "go".
type LimitType string

const (
	LimitDepth    LimitType = "depth"
	LimitMovetime LimitType = "movetime"
	LimitNodes    LimitType = "nodes"
	LimitInfinite LimitType = "infinite"
)

// MaxMultiPV caps the number of lines requested from an engine.
const MaxMultiPV = 10

// Def is an engine declaration, as written in config.toml.
// Zero Threads or HashMB means "leave the engine's default".
type Def struct {
	ID           string            `toml:"id"`
	Name         string            `toml:"name"`
	Path         string            `toml:"path"`
	Enabled      bool              `toml:"enabled"`
	ArrowColor   string            `toml:"arrow_color"`
	LimitType    LimitType         `toml:"limit_type"`
	LimitValue   int               `toml:"limit_value"`
	MultiPV      int               `toml:"multipv"`
	Threads      int               `toml:"threads"`
	HashMB       int               `toml:"hash_mb"`
	ExtraOptions map[string]string `toml:"extra_options"`
}

var (
	idPattern    = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
	colorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

// Normalize fills in defaults for optional fields.
func (d *Def) Normalize() {
	if d.Name == "" {
		d.Name = d.ID
	}
	if d.MultiPV == 0 {
		d.MultiPV = 1
	}
	if d.LimitType == LimitInfinite {
		d.LimitValue = 0
	}
}

// Validate reports the first problem found in the definition.
func (d Def) Validate() error {
	if !idPattern.MatchString(d.ID) {
		return fmt.Errorf("invalid id %q: use 1-32 chars of a-z, 0-9, '_' or '-'", d.ID)
	}
	if d.Path == "" {
		return errors.New("path is required")
	}
	if !colorPattern.MatchString(d.ArrowColor) {
		return fmt.Errorf("invalid arrow_color %q: use #rrggbb", d.ArrowColor)
	}
	switch d.LimitType {
	case LimitDepth, LimitMovetime, LimitNodes:
		if d.LimitValue <= 0 {
			return fmt.Errorf("limit_value must be > 0 for limit_type %q", d.LimitType)
		}
	case LimitInfinite:
	default:
		return fmt.Errorf("invalid limit_type %q: use depth, movetime, nodes or infinite", d.LimitType)
	}
	if d.MultiPV < 1 || d.MultiPV > MaxMultiPV {
		return fmt.Errorf("multipv must be between 1 and %d", MaxMultiPV)
	}
	if d.Threads < 0 {
		return errors.New("threads must be >= 0")
	}
	if d.HashMB < 0 {
		return errors.New("hash_mb must be >= 0")
	}
	if strings.ContainsAny(d.Name, "\r\n") || len(d.Name) > 64 {
		return errors.New("invalid name")
	}
	for k, v := range d.ExtraOptions {
		if strings.TrimSpace(k) == "" || strings.ContainsAny(k+v, "\r\n") {
			return fmt.Errorf("invalid extra option %q", k)
		}
		if isCoreOption(k) {
			return fmt.Errorf("extra option %q: use the dedicated setting instead", k)
		}
	}
	return nil
}

// isCoreOption reports whether a UCI option is managed by a Def field (or
// by the UCI client itself) rather than extra_options.
func isCoreOption(name string) bool {
	switch strings.ToLower(name) {
	case "multipv", "threads", "hash", "uci_showwdl":
		return true
	}
	return false
}

// Clone returns a deep copy of d.
func (d Def) Clone() Def {
	if d.ExtraOptions != nil {
		d.ExtraOptions = maps.Clone(d.ExtraOptions)
	}
	return d
}
