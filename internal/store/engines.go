package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Zetsumeii/chesslab/internal/engine"
)

// Engines returns all stored engine settings.
func (s *Store) Engines(ctx context.Context) ([]engine.Def, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, path, enabled, arrow_color, limit_type, limit_value,
		       multipv, threads, hash_mb, extra_options
		FROM engines ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("list engines: %w", err)
	}
	defer rows.Close()
	var defs []engine.Def
	for rows.Next() {
		var (
			d     engine.Def
			extra string
		)
		if err := rows.Scan(&d.ID, &d.Name, &d.Path, &d.Enabled, &d.ArrowColor, &d.LimitType,
			&d.LimitValue, &d.MultiPV, &d.Threads, &d.HashMB, &extra); err != nil {
			return nil, fmt.Errorf("list engines: %w", err)
		}
		if err := json.Unmarshal([]byte(extra), &d.ExtraOptions); err != nil {
			return nil, fmt.Errorf("engine %s: extra_options: %w", d.ID, err)
		}
		defs = append(defs, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list engines: %w", err)
	}
	return defs, nil
}

// SaveEngine creates or replaces an engine's settings.
func (s *Store) SaveEngine(ctx context.Context, d engine.Def) error {
	extra := d.ExtraOptions
	if extra == nil {
		extra = map[string]string{}
	}
	b, err := json.Marshal(extra)
	if err != nil {
		return fmt.Errorf("save engine %s: %w", d.ID, err)
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO engines (id, name, path, enabled, arrow_color, limit_type, limit_value,
		                     multipv, threads, hash_mb, extra_options)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET
			name = excluded.name, path = excluded.path, enabled = excluded.enabled,
			arrow_color = excluded.arrow_color, limit_type = excluded.limit_type,
			limit_value = excluded.limit_value, multipv = excluded.multipv,
			threads = excluded.threads, hash_mb = excluded.hash_mb,
			extra_options = excluded.extra_options`,
		d.ID, d.Name, d.Path, d.Enabled, d.ArrowColor, string(d.LimitType), d.LimitValue,
		d.MultiPV, d.Threads, d.HashMB, string(b))
	if err != nil {
		return fmt.Errorf("save engine %s: %w", d.ID, err)
	}
	return nil
}
