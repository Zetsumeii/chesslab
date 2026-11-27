// Package engine holds engine definitions and, later, the engine registry
// and multi-engine orchestration.
package engine

import (
	"errors"
	"fmt"
	"regexp"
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
	return nil
}
