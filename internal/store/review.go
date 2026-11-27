package store

import (
	"context"
	"fmt"
	"time"
)

// ReviewStat is the review history summary of one repertoire position.
type ReviewStat struct {
	PositionKey    string `json:"position_key"`
	Attempts       int    `json:"attempts"`
	Failures       int    `json:"failures"`
	LastReviewedAt *int64 `json:"last_reviewed_at,omitempty"`
	LastCorrect    *bool  `json:"last_correct,omitempty"`
	Streak         int    `json:"streak"`
	DueAt          *int64 `json:"due_at,omitempty"`
}

// RecordReview logs one answer and updates the position's statistics.
// It returns ErrNotFound if the user has no move at that position in the
// repertoire.
func (s *Store) RecordReview(ctx context.Context, repID int64, positionKey string, correct bool, playedUCI string, at time.Time) (ReviewStat, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ReviewStat{}, fmt.Errorf("record review: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit

	var n int
	if err := tx.QueryRowContext(ctx, `
		SELECT count(*) FROM repertoire_moves
		WHERE repertoire_id = ? AND from_key = ? AND is_user_move = 1`, repID, positionKey).Scan(&n); err != nil {
		return ReviewStat{}, fmt.Errorf("record review: %w", err)
	}
	if n == 0 {
		return ReviewStat{}, ErrNotFound
	}
	ts := at.Unix()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO review_log (repertoire_id, position_key, reviewed_at, correct, played_uci)
		VALUES (?, ?, ?, ?, ?)`, repID, positionKey, ts, correct, playedUCI); err != nil {
		return ReviewStat{}, fmt.Errorf("record review: %w", err)
	}
	var st ReviewStat
	err = tx.QueryRowContext(ctx, `
		INSERT INTO review_stats (repertoire_id, position_key, attempts, failures, last_reviewed_at, last_correct, streak)
		VALUES (?1, ?2, 1, NOT ?3, ?4, ?3, ?3)
		ON CONFLICT (repertoire_id, position_key) DO UPDATE SET
			attempts = attempts + 1,
			failures = failures + NOT ?3,
			last_reviewed_at = ?4,
			last_correct = ?3,
			streak = CASE WHEN ?3 THEN streak + 1 ELSE 0 END
		RETURNING position_key, attempts, failures, last_reviewed_at, last_correct, streak, due_at`,
		repID, positionKey, correct, ts).Scan(&st.PositionKey, &st.Attempts, &st.Failures,
		&st.LastReviewedAt, &st.LastCorrect, &st.Streak, &st.DueAt)
	if err != nil {
		return ReviewStat{}, fmt.Errorf("record review: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return ReviewStat{}, fmt.Errorf("record review: %w", err)
	}
	return st, nil
}

// ReviewStats returns the statistics of every reviewed position.
func (s *Store) ReviewStats(ctx context.Context, repID int64) ([]ReviewStat, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT position_key, attempts, failures, last_reviewed_at, last_correct, streak, due_at
		FROM review_stats WHERE repertoire_id = ?`, repID)
	if err != nil {
		return nil, fmt.Errorf("review stats: %w", err)
	}
	defer rows.Close()
	out := []ReviewStat{}
	for rows.Next() {
		var st ReviewStat
		if err := rows.Scan(&st.PositionKey, &st.Attempts, &st.Failures, &st.LastReviewedAt, &st.LastCorrect, &st.Streak, &st.DueAt); err != nil {
			return nil, fmt.Errorf("review stats: %w", err)
		}
		out = append(out, st)
	}
	return out, rows.Err()
}
