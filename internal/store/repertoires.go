package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Repertoire is an opening repertoire for one color.
type Repertoire struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Color     string `json:"color"` // "white" or "black"
	CreatedAt int64  `json:"created_at"`
	MoveCount int    `json:"move_count"`
}

// RepMove is one move of a repertoire, from one position to another.
type RepMove struct {
	FromKey    string `json:"from_key"`
	UCI        string `json:"uci"`
	SAN        string `json:"san"`
	ToKey      string `json:"to_key"`
	IsUserMove bool   `json:"is_user_move"`
	IsMain     bool   `json:"is_main"`
	Comment    string `json:"comment"`
	NAGs       []int  `json:"nags"` // PGN symbols, e.g. 1 = !, 14 = ⩲; never nil when read
	CreatedAt  int64  `json:"created_at"`
}

// encodeNAGs stores NAGs as space-separated numbers.
func encodeNAGs(nags []int) string {
	parts := make([]string, len(nags))
	for i, n := range nags {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, " ")
}

// decodeNAGs reads what encodeNAGs wrote, skipping anything malformed.
func decodeNAGs(s string) []int {
	out := []int{}
	for _, f := range strings.Fields(s) {
		if n, err := strconv.Atoi(f); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// Repertoires lists repertoires with their move counts.
func (s *Store) Repertoires(ctx context.Context) ([]Repertoire, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT r.id, r.name, r.color, r.created_at, count(m.uci)
		FROM repertoires r LEFT JOIN repertoire_moves m ON m.repertoire_id = r.id
		GROUP BY r.id ORDER BY r.name COLLATE NOCASE, r.id`)
	if err != nil {
		return nil, fmt.Errorf("list repertoires: %w", err)
	}
	defer rows.Close()
	out := []Repertoire{}
	for rows.Next() {
		var r Repertoire
		if err := rows.Scan(&r.ID, &r.Name, &r.Color, &r.CreatedAt, &r.MoveCount); err != nil {
			return nil, fmt.Errorf("list repertoires: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Repertoire returns one repertoire.
func (s *Store) Repertoire(ctx context.Context, id int64) (Repertoire, error) {
	var r Repertoire
	err := s.db.QueryRowContext(ctx, `
		SELECT r.id, r.name, r.color, r.created_at,
		       (SELECT count(*) FROM repertoire_moves WHERE repertoire_id = r.id)
		FROM repertoires r WHERE r.id = ?`, id).Scan(&r.ID, &r.Name, &r.Color, &r.CreatedAt, &r.MoveCount)
	if errors.Is(err, sql.ErrNoRows) {
		return Repertoire{}, ErrNotFound
	}
	if err != nil {
		return Repertoire{}, fmt.Errorf("get repertoire: %w", err)
	}
	return r, nil
}

// CreateRepertoire creates an empty repertoire.
func (s *Store) CreateRepertoire(ctx context.Context, name, color string) (int64, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO repertoires (name, color, created_at) VALUES (?, ?, ?)`,
		name, color, time.Now().Unix())
	if err != nil {
		return 0, fmt.Errorf("create repertoire: %w", err)
	}
	return res.LastInsertId()
}

// RenameRepertoire renames a repertoire.
func (s *Store) RenameRepertoire(ctx context.Context, id int64, name string) error {
	return s.execOne(ctx, "rename repertoire", `UPDATE repertoires SET name = ? WHERE id = ?`, name, id)
}

// DeleteRepertoire deletes a repertoire and its moves.
func (s *Store) DeleteRepertoire(ctx context.Context, id int64) error {
	return s.execOne(ctx, "delete repertoire", `DELETE FROM repertoires WHERE id = ?`, id)
}

// execOne runs a statement that must affect exactly one row.
func (s *Store) execOne(ctx context.Context, op, query string, args ...any) error {
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// RepertoireMoves returns all moves of a repertoire.
func (s *Store) RepertoireMoves(ctx context.Context, id int64) ([]RepMove, error) {
	return queryMoves(ctx, s.db, id)
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func queryMoves(ctx context.Context, q querier, id int64) ([]RepMove, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT from_key, uci, san, to_key, is_user_move, is_main, comment, nags, created_at
		FROM repertoire_moves WHERE repertoire_id = ? ORDER BY from_key, created_at, uci`, id)
	if err != nil {
		return nil, fmt.Errorf("list repertoire moves: %w", err)
	}
	defer rows.Close()
	out := []RepMove{}
	for rows.Next() {
		var m RepMove
		var nags string
		if err := rows.Scan(&m.FromKey, &m.UCI, &m.SAN, &m.ToKey, &m.IsUserMove, &m.IsMain, &m.Comment, &nags, &m.CreatedAt); err != nil {
			return nil, fmt.Errorf("list repertoire moves: %w", err)
		}
		m.NAGs = decodeNAGs(nags)
		out = append(out, m)
	}
	return out, rows.Err()
}

// AddRepertoireMoves inserts moves, skipping those already present (same
// position and move). A user move becomes the main one if its position
// has no main move yet. An existing move keeps its comment and NAGs, but
// gets the new NAGs if it has none. Returns how many moves were added.
func (s *Store) AddRepertoireMoves(ctx context.Context, id int64, moves []RepMove) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("add repertoire moves: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit

	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM repertoires WHERE id = ?`, id).Scan(&exists); err != nil {
		return 0, fmt.Errorf("add repertoire moves: %w", err)
	}
	if exists == 0 {
		return 0, ErrNotFound
	}
	insert, err := tx.PrepareContext(ctx, `
		INSERT INTO repertoire_moves (repertoire_id, from_key, uci, san, to_key, is_user_move, is_main, comment, nags, created_at)
		VALUES (?1, ?2, ?3, ?4, ?5, ?6,
		        ?6 AND NOT EXISTS (SELECT 1 FROM repertoire_moves
		                           WHERE repertoire_id = ?1 AND from_key = ?2 AND is_main = 1),
		        ?7, ?8, ?9)
		ON CONFLICT (repertoire_id, from_key, uci) DO NOTHING`)
	if err != nil {
		return 0, fmt.Errorf("add repertoire moves: %w", err)
	}
	defer insert.Close()
	fill, err := tx.PrepareContext(ctx, `
		UPDATE repertoire_moves SET nags = ?4
		WHERE repertoire_id = ?1 AND from_key = ?2 AND uci = ?3 AND nags = ''`)
	if err != nil {
		return 0, fmt.Errorf("add repertoire moves: %w", err)
	}
	defer fill.Close()
	now := time.Now().UnixMilli() // ms: keeps the insertion order of a batch mostly stable
	added := 0
	for i, m := range moves {
		nags := encodeNAGs(m.NAGs)
		res, err := insert.ExecContext(ctx, id, m.FromKey, m.UCI, m.SAN, m.ToKey, m.IsUserMove, m.Comment, nags, now+int64(i))
		if err != nil {
			return 0, fmt.Errorf("add repertoire move %s: %w", m.UCI, err)
		}
		n, _ := res.RowsAffected()
		added += int(n)
		if n == 0 && nags != "" {
			if _, err := fill.ExecContext(ctx, id, m.FromKey, m.UCI, nags); err != nil {
				return 0, fmt.Errorf("add repertoire move %s: %w", m.UCI, err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("add repertoire moves: %w", err)
	}
	return added, nil
}

// SetRepertoireMain makes a user move the main one at its position.
func (s *Store) SetRepertoireMain(ctx context.Context, id int64, fromKey, uci string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("set main move: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit
	var user bool
	err = tx.QueryRowContext(ctx, `SELECT is_user_move FROM repertoire_moves WHERE repertoire_id = ? AND from_key = ? AND uci = ?`,
		id, fromKey, uci).Scan(&user)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("set main move: %w", err)
	}
	if !user {
		return errors.New("only your own moves can be main")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE repertoire_moves SET is_main = (uci = ?)
		WHERE repertoire_id = ? AND from_key = ? AND is_user_move = 1`, uci, id, fromKey); err != nil {
		return fmt.Errorf("set main move: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("set main move: %w", err)
	}
	return nil
}

// SetRepertoireComment sets a move's comment.
func (s *Store) SetRepertoireComment(ctx context.Context, id int64, fromKey, uci, comment string) error {
	return s.execOne(ctx, "set comment", `
		UPDATE repertoire_moves SET comment = ? WHERE repertoire_id = ? AND from_key = ? AND uci = ?`,
		comment, id, fromKey, uci)
}

// SetRepertoireNAGs sets a move's NAGs (nil clears them).
func (s *Store) SetRepertoireNAGs(ctx context.Context, id int64, fromKey, uci string, nags []int) error {
	return s.execOne(ctx, "set NAGs", `
		UPDATE repertoire_moves SET nags = ? WHERE repertoire_id = ? AND from_key = ? AND uci = ?`,
		encodeNAGs(nags), id, fromKey, uci)
}

// DeleteRepertoireMoves deletes the moves chosen by plan, which receives
// all moves of the repertoire, in one transaction. Positions left with
// user moves but no main one get a new main move. Returns how many moves
// were deleted.
func (s *Store) DeleteRepertoireMoves(ctx context.Context, id int64, plan func([]RepMove) []RepMove) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("delete repertoire moves: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit
	all, err := queryMoves(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	doomed := plan(all)
	if len(doomed) == 0 {
		return 0, ErrNotFound
	}
	del, err := tx.PrepareContext(ctx, `DELETE FROM repertoire_moves WHERE repertoire_id = ? AND from_key = ? AND uci = ?`)
	if err != nil {
		return 0, fmt.Errorf("delete repertoire moves: %w", err)
	}
	defer del.Close()
	for _, m := range doomed {
		if _, err := del.ExecContext(ctx, id, m.FromKey, m.UCI); err != nil {
			return 0, fmt.Errorf("delete repertoire moves: %w", err)
		}
	}
	// Promote the oldest remaining user move where the main one was deleted.
	if _, err := tx.ExecContext(ctx, `
		UPDATE repertoire_moves SET is_main = 1
		WHERE repertoire_id = ?1 AND is_user_move = 1
		  AND NOT EXISTS (SELECT 1 FROM repertoire_moves m2
		                  WHERE m2.repertoire_id = ?1 AND m2.from_key = repertoire_moves.from_key AND m2.is_main = 1)
		  AND uci = (SELECT m3.uci FROM repertoire_moves m3
		             WHERE m3.repertoire_id = ?1 AND m3.from_key = repertoire_moves.from_key AND m3.is_user_move = 1
		             ORDER BY m3.created_at, m3.uci LIMIT 1)`, id); err != nil {
		return 0, fmt.Errorf("delete repertoire moves: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("delete repertoire moves: %w", err)
	}
	return len(doomed), nil
}
