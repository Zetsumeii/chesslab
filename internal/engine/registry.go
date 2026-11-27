package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
)

// Store persists engine settings.
type Store interface {
	Engines(ctx context.Context) ([]Def, error)
	SaveEngine(ctx context.Context, d Def) error
}

// ErrNotFound is returned for an unknown engine id.
var ErrNotFound = errors.New("engine not found")

// Registry holds the engines declared in config.toml. The config provides
// the set of engines, their paths and default settings; settings changed
// by the user are persisted in the store and win over the defaults.
type Registry struct {
	log      *slog.Logger
	store    Store
	engines  []*Engine // config order
	defaults map[string]Def

	mu sync.Mutex // serializes updates
}

// NewRegistry builds the registry from the config's engines, merged with
// stored settings. Engines without stored settings are saved with their
// defaults.
func NewRegistry(ctx context.Context, defaults []Def, store Store, log *slog.Logger) (*Registry, error) {
	stored, err := store.Engines(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]Def, len(stored))
	for _, d := range stored {
		byID[d.ID] = d
	}
	r := &Registry{log: log, store: store, defaults: make(map[string]Def, len(defaults))}
	for _, def := range defaults {
		r.defaults[def.ID] = def.Clone()
		d, ok := byID[def.ID]
		if ok {
			d.Path = def.Path // the path always comes from the config
			if err := d.Validate(); err != nil {
				log.Warn("stored engine settings are invalid, using config defaults", "engine", def.ID, "err", err)
				ok = false
			}
		}
		if !ok {
			d = def.Clone()
		}
		if err := store.SaveEngine(ctx, d); err != nil {
			return nil, err
		}
		r.engines = append(r.engines, New(d, log))
	}
	return r, nil
}

// Engines returns all engines in config order.
func (r *Registry) Engines() []*Engine { return slices.Clone(r.engines) }

// Get returns the engine with the given id.
func (r *Registry) Get(id string) (*Engine, error) {
	for _, e := range r.engines {
		if e.Def().ID == id {
			return e, nil
		}
	}
	return nil, fmt.Errorf("%w: %q", ErrNotFound, id)
}

// Update validates and applies new settings for an engine. The id and
// path can't be changed. Returns the settings now in effect.
func (r *Registry) Update(ctx context.Context, id string, d Def) (Def, error) {
	e, err := r.Get(id)
	if err != nil {
		return Def{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	cur := e.Def()
	d.ID, d.Path = cur.ID, cur.Path
	d.Normalize()
	if err := d.Validate(); err != nil {
		return Def{}, err
	}
	if err := r.store.SaveEngine(ctx, d); err != nil {
		return Def{}, err
	}
	e.SetDef(d)
	if d.Enabled && !cur.Enabled {
		r.warm(e)
	}
	return d, nil
}

// Reset restores an engine's settings from the config.
func (r *Registry) Reset(ctx context.Context, id string) (Def, error) {
	def, ok := r.defaults[id]
	if !ok {
		return Def{}, fmt.Errorf("%w: %q", ErrNotFound, id)
	}
	return r.Update(ctx, id, def.Clone())
}

// WarmEnabled starts the enabled engines in the background, so the first
// analysis doesn't wait for them.
func (r *Registry) WarmEnabled() {
	for _, e := range r.engines {
		if e.Def().Enabled {
			r.warm(e)
		}
	}
}

func (r *Registry) warm(e *Engine) {
	go func() {
		if err := e.Warm(context.Background()); err != nil && !errors.Is(err, ErrClosed) {
			d := e.Def()
			r.log.Error("engine failed to start", "engine", d.ID, "path", d.Path, "err", err)
			return
		}
		if !e.Def().Enabled { // disabled while starting
			e.stopProcess()
		}
	}()
}

// Close stops all engines.
func (r *Registry) Close() {
	for _, e := range r.engines {
		e.Close()
	}
}
