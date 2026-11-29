// Package repertoire holds the rules of opening repertoires: which moves
// are the user's, input validation, and branch deletion in the position
// graph. Storage is in internal/store.
package repertoire

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/Zetsumeii/chesslab/internal/analysis"
	"github.com/Zetsumeii/chesslab/internal/store"
)

// InitialKey is the position key of the standard starting position.
const InitialKey = "rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq -"

// MaxBatch bounds how many moves one import may add.
const MaxBatch = 50000

var (
	uciPattern = regexp.MustCompile(`^[a-h][1-8][a-h][1-8][qrbn]?$`)
	sanPattern = regexp.MustCompile(`^[a-hxKQRBNO1-8=+#\-]{2,10}$`)
)

// ValidColor reports whether c is "white" or "black".
func ValidColor(c string) bool { return c == "white" || c == "black" }

// ValidName checks a repertoire name.
func ValidName(name string) error {
	if strings.TrimSpace(name) == "" || len(name) > 100 || strings.ContainsAny(name, "\r\n") {
		return errors.New("name must be 1-100 characters on one line")
	}
	return nil
}

// sideOf returns the side to move of a position key, validating it.
func sideOf(key string) (byte, error) {
	if len(strings.Fields(key)) != 4 {
		return 0, fmt.Errorf("invalid position key %q", key)
	}
	return analysis.SideToMove(key)
}

// Prepare validates moves sent by the frontend for a repertoire of the
// given color and marks the user's moves (those played from positions
// where that color is to move).
func Prepare(color string, moves []store.RepMove) ([]store.RepMove, error) {
	if len(moves) == 0 || len(moves) > MaxBatch {
		return nil, fmt.Errorf("want 1 to %d moves", MaxBatch)
	}
	out := make([]store.RepMove, len(moves))
	for i, m := range moves {
		if err := validMove(m.FromKey, m.ToKey, m.UCI, m.SAN); err != nil {
			return nil, fmt.Errorf("move %d: %w", i, err)
		}
		side, _ := sideOf(m.FromKey)
		if err := ValidComment(m.Comment); err != nil {
			return nil, fmt.Errorf("move %d: %w", i, err)
		}
		if err := ValidNAGs(m.NAGs); err != nil {
			return nil, fmt.Errorf("move %d: %w", i, err)
		}
		out[i] = store.RepMove{
			FromKey: m.FromKey, UCI: m.UCI, SAN: m.SAN, ToKey: m.ToKey, Comment: m.Comment, NAGs: m.NAGs,
			IsUserMove: side == color[0], // 'w' / 'b'
		}
	}
	return out, nil
}

// ValidComment checks a move comment.
func ValidComment(c string) error {
	if len(c) > 2000 {
		return errors.New("comment too long (max 2000 characters)")
	}
	return nil
}

// MaxNAGs bounds how many PGN symbols one move may have.
const MaxNAGs = 8

// ValidNAGs checks a move's PGN symbols: at most MaxNAGs, each 1-255, no
// duplicates.
func ValidNAGs(nags []int) error {
	if len(nags) > MaxNAGs {
		return fmt.Errorf("too many symbols (max %d)", MaxNAGs)
	}
	for i, n := range nags {
		if n < 1 || n > 255 {
			return fmt.Errorf("invalid symbol $%d", n)
		}
		if slices.Contains(nags[:i], n) {
			return fmt.Errorf("duplicate symbol $%d", n)
		}
	}
	return nil
}

// Branch returns the moves to delete when removing the move (fromKey,
// uci): the move itself and every move that can no longer be reached from
// the repertoire's roots. Lines still reachable through a transposition
// are kept. Roots are the positions with no incoming move, plus the
// standard starting position. Returns nil if the move doesn't exist.
func Branch(moves []store.RepMove, fromKey, uci string) []store.RepMove {
	target := -1
	incoming := make(map[string]bool, len(moves))
	out := make(map[string][]int, len(moves))
	for i, m := range moves {
		if m.FromKey == fromKey && m.UCI == uci {
			target = i
		}
		incoming[m.ToKey] = true
		out[m.FromKey] = append(out[m.FromKey], i)
	}
	if target < 0 {
		return nil
	}

	reached := make(map[string]bool)
	var queue []string
	for key := range out {
		if !incoming[key] || key == InitialKey {
			reached[key] = true
			queue = append(queue, key)
		}
	}
	for len(queue) > 0 {
		key := queue[0]
		queue = queue[1:]
		for _, i := range out[key] {
			if i == target {
				continue
			}
			if to := moves[i].ToKey; !reached[to] {
				reached[to] = true
				queue = append(queue, to)
			}
		}
	}

	doomed := []store.RepMove{moves[target]}
	for i, m := range moves {
		if i != target && !reached[m.FromKey] {
			doomed = append(doomed, m)
		}
	}
	return doomed
}

// ValidReview checks a review answer: a position key and the move played
// (empty if none).
func ValidReview(positionKey, uci string) error {
	if _, err := sideOf(positionKey); err != nil {
		return err
	}
	if uci != "" && !uciPattern.MatchString(uci) {
		return fmt.Errorf("invalid move %q", uci)
	}
	return nil
}

// validMove checks the fields of a move between two position keys.
func validMove(fromKey, toKey, uci, san string) error {
	if _, err := sideOf(fromKey); err != nil {
		return err
	}
	if _, err := sideOf(toKey); err != nil {
		return err
	}
	if !uciPattern.MatchString(uci) || !sanPattern.MatchString(san) {
		return fmt.Errorf("invalid move %q / %q", uci, san)
	}
	return nil
}

// Limits of a player book.
const (
	MaxBookMoves = 200000
	MaxBookPlies = 200
)

var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{2,30}$`)

// ValidBook checks a player book built by the frontend.
func ValidBook(b store.PlayerBook, moves []store.BookMove) error {
	switch {
	case b.Source != "lichess" && b.Source != "chesscom":
		return errors.New("source must be lichess or chesscom")
	case !usernamePattern.MatchString(b.Username):
		return errors.New("invalid username")
	case !ValidColor(b.Color):
		return errors.New("color must be white or black")
	case b.Games < 1:
		return errors.New("a book needs at least one game")
	case b.MaxPlies < 1 || b.MaxPlies > MaxBookPlies:
		return fmt.Errorf("depth must be 1 to %d plies", MaxBookPlies)
	case len(b.Speeds) > 100 || strings.ContainsAny(b.Speeds, "\r\n"):
		return errors.New("invalid time controls")
	case len(moves) > MaxBookMoves:
		return fmt.Errorf("at most %d moves", MaxBookMoves)
	}
	for i, m := range moves {
		if err := validMove(m.FromKey, m.ToKey, m.UCI, m.SAN); err != nil {
			return fmt.Errorf("move %d: %w", i, err)
		}
		if m.Games < 1 || m.Wins < 0 || m.Draws < 0 || m.Losses < 0 || m.Wins+m.Draws+m.Losses > m.Games {
			return fmt.Errorf("move %d: inconsistent counts", i)
		}
	}
	return nil
}
