package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// CacheEntry is the best known analysis of a position by one engine.
type CacheEntry struct {
	Depth  int
	Nodes  int64
	TimeMS int64
	Lines  []byte // JSON
}

// CachedAnalysis returns the cached analysis, or ErrNotFound.
func (s *Store) CachedAnalysis(ctx context.Context, positionKey, engineID, settingsHash string) (CacheEntry, error) {
	var e CacheEntry
	err := s.db.QueryRowContext(ctx, `
		SELECT depth, nodes, time_ms, lines FROM analysis_cache
		WHERE position_key = ? AND engine_id = ? AND settings_hash = ?`,
		positionKey, engineID, settingsHash).Scan(&e.Depth, &e.Nodes, &e.TimeMS, &e.Lines)
	if errors.Is(err, sql.ErrNoRows) {
		return CacheEntry{}, ErrNotFound
	}
	if err != nil {
		return CacheEntry{}, fmt.Errorf("get cached analysis: %w", err)
	}
	return e, nil
}

// CacheAnalysis stores an analysis unless a deeper one is already cached.
func (s *Store) CacheAnalysis(ctx context.Context, positionKey, engineID, settingsHash string, e CacheEntry) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO analysis_cache (position_key, engine_id, settings_hash, depth, nodes, time_ms, lines, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (position_key, engine_id, settings_hash) DO UPDATE SET
			depth = excluded.depth, nodes = excluded.nodes, time_ms = excluded.time_ms,
			lines = excluded.lines, updated_at = excluded.updated_at
		WHERE excluded.depth > analysis_cache.depth
		   OR (excluded.depth = analysis_cache.depth AND excluded.nodes > analysis_cache.nodes)`,
		positionKey, engineID, settingsHash, e.Depth, e.Nodes, e.TimeMS, string(e.Lines), time.Now().Unix())
	if err != nil {
		return fmt.Errorf("cache analysis: %w", err)
	}
	return nil
}

// Game is a stored game.
type Game struct {
	ID        int64   `json:"id"`
	Source    string  `json:"source"`
	SourceID  string  `json:"source_id"`
	PGN       string  `json:"pgn,omitempty"`
	White     string  `json:"white"`
	Black     string  `json:"black"`
	WhiteElo  *int    `json:"white_elo,omitempty"`
	BlackElo  *int    `json:"black_elo,omitempty"`
	Result    string  `json:"result"`
	Date      string  `json:"date"`
	Event     string  `json:"event"`
	URL       string  `json:"url"`
	Analysis  *string `json:"analysis,omitempty"` // raw JSON
	Analyzed  bool    `json:"analyzed"`
	CreatedAt int64   `json:"created_at"`
}

// SaveGame inserts a game, or updates the existing one with the same
// source and source id. Returns its id. The analysis is left untouched.
func (s *Store) SaveGame(ctx context.Context, g Game) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO games (source, source_id, pgn, white, black, white_elo, black_elo, result, date, event, url, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (source, source_id) DO UPDATE SET
			pgn = excluded.pgn, white = excluded.white, black = excluded.black,
			white_elo = excluded.white_elo, black_elo = excluded.black_elo, result = excluded.result,
			date = excluded.date, event = excluded.event, url = excluded.url
		RETURNING id`,
		g.Source, g.SourceID, g.PGN, g.White, g.Black, g.WhiteElo, g.BlackElo, g.Result, g.Date, g.Event, g.URL,
		time.Now().Unix()).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("save game: %w", err)
	}
	return id, nil
}

// SetGameAnalysis stores the JSON result of a full-game analysis.
func (s *Store) SetGameAnalysis(ctx context.Context, id int64, analysis []byte) error {
	res, err := s.db.ExecContext(ctx, `UPDATE games SET analysis = ? WHERE id = ?`, string(analysis), id)
	if err != nil {
		return fmt.Errorf("set game analysis: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Games lists games, newest first, without PGN or analysis.
func (s *Store) Games(ctx context.Context, limit int) ([]Game, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, source, source_id, white, black, white_elo, black_elo, result, date, event, url,
		       analysis IS NOT NULL, created_at
		FROM games ORDER BY created_at DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("list games: %w", err)
	}
	defer rows.Close()
	games := []Game{}
	for rows.Next() {
		var g Game
		if err := rows.Scan(&g.ID, &g.Source, &g.SourceID, &g.White, &g.Black, &g.WhiteElo, &g.BlackElo,
			&g.Result, &g.Date, &g.Event, &g.URL, &g.Analyzed, &g.CreatedAt); err != nil {
			return nil, fmt.Errorf("list games: %w", err)
		}
		games = append(games, g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list games: %w", err)
	}
	return games, nil
}

// Game returns one game with its PGN and analysis.
func (s *Store) Game(ctx context.Context, id int64) (Game, error) {
	var g Game
	err := s.db.QueryRowContext(ctx, `
		SELECT id, source, source_id, pgn, white, black, white_elo, black_elo, result, date, event, url,
		       analysis, created_at
		FROM games WHERE id = ?`, id).Scan(&g.ID, &g.Source, &g.SourceID, &g.PGN, &g.White, &g.Black,
		&g.WhiteElo, &g.BlackElo, &g.Result, &g.Date, &g.Event, &g.URL, &g.Analysis, &g.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Game{}, ErrNotFound
	}
	if err != nil {
		return Game{}, fmt.Errorf("get game: %w", err)
	}
	g.Analyzed = g.Analysis != nil
	return g, nil
}

// DeleteGame deletes a game.
func (s *Store) DeleteGame(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM games WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete game: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
