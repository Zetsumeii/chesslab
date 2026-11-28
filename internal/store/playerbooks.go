package store

import (
	"context"
	"fmt"
	"time"
)

// PlayerBook describes a book built from a player's games.
type PlayerBook struct {
	ID        int64  `json:"id"`
	Source    string `json:"source"`
	Username  string `json:"username"`
	Color     string `json:"color"`
	Games     int    `json:"games"`
	MaxPlies  int    `json:"max_plies"`
	Speeds    string `json:"speeds"`
	CreatedAt int64  `json:"created_at"`
	MoveCount int    `json:"move_count"`
}

// BookMove is a move of a player book with its statistics, from the
// player's point of view (wins are the player's wins).
type BookMove struct {
	FromKey string `json:"from_key"`
	UCI     string `json:"uci"`
	SAN     string `json:"san"`
	ToKey   string `json:"to_key"`
	Games   int    `json:"games"`
	Wins    int    `json:"wins"`
	Draws   int    `json:"draws"`
	Losses  int    `json:"losses"`
}

// CreatePlayerBook stores a book and its moves.
func (s *Store) CreatePlayerBook(ctx context.Context, b PlayerBook, moves []BookMove) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("create player book: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit
	res, err := tx.ExecContext(ctx, `
		INSERT INTO player_books (source, username, color, games, max_plies, speeds, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		b.Source, b.Username, b.Color, b.Games, b.MaxPlies, b.Speeds, time.Now().Unix())
	if err != nil {
		return 0, fmt.Errorf("create player book: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("create player book: %w", err)
	}
	insert, err := tx.PrepareContext(ctx, `
		INSERT INTO player_book_moves (book_id, from_key, uci, san, to_key, games, wins, draws, losses)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return 0, fmt.Errorf("create player book: %w", err)
	}
	defer insert.Close()
	for _, m := range moves {
		if _, err := insert.ExecContext(ctx, id, m.FromKey, m.UCI, m.SAN, m.ToKey, m.Games, m.Wins, m.Draws, m.Losses); err != nil {
			return 0, fmt.Errorf("create player book: move %s: %w", m.UCI, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("create player book: %w", err)
	}
	return id, nil
}

// PlayerBooks lists the books, newest first.
func (s *Store) PlayerBooks(ctx context.Context) ([]PlayerBook, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT b.id, b.source, b.username, b.color, b.games, b.max_plies, b.speeds, b.created_at,
		       (SELECT count(*) FROM player_book_moves m WHERE m.book_id = b.id)
		FROM player_books b ORDER BY b.created_at DESC, b.id DESC`)
	if err != nil {
		return nil, fmt.Errorf("list player books: %w", err)
	}
	defer rows.Close()
	out := []PlayerBook{}
	for rows.Next() {
		var b PlayerBook
		if err := rows.Scan(&b.ID, &b.Source, &b.Username, &b.Color, &b.Games, &b.MaxPlies, &b.Speeds, &b.CreatedAt, &b.MoveCount); err != nil {
			return nil, fmt.Errorf("list player books: %w", err)
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// PlayerBookMoves returns a book's moves, or ErrNotFound if the book
// doesn't exist.
func (s *Store) PlayerBookMoves(ctx context.Context, id int64) ([]BookMove, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM player_books WHERE id = ?`, id).Scan(&n); err != nil {
		return nil, fmt.Errorf("player book moves: %w", err)
	}
	if n == 0 {
		return nil, ErrNotFound
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT from_key, uci, san, to_key, games, wins, draws, losses
		FROM player_book_moves WHERE book_id = ?`, id)
	if err != nil {
		return nil, fmt.Errorf("player book moves: %w", err)
	}
	defer rows.Close()
	out := []BookMove{}
	for rows.Next() {
		var m BookMove
		if err := rows.Scan(&m.FromKey, &m.UCI, &m.SAN, &m.ToKey, &m.Games, &m.Wins, &m.Draws, &m.Losses); err != nil {
			return nil, fmt.Errorf("player book moves: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// DeletePlayerBook deletes a book and its moves.
func (s *Store) DeletePlayerBook(ctx context.Context, id int64) error {
	return s.execOne(ctx, "delete player book", `DELETE FROM player_books WHERE id = ?`, id)
}
