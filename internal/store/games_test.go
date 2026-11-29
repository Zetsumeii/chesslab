package store

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

func TestAnalysisCacheKeepsDeepest(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	key := "rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq -"

	if _, err := s.CachedAnalysis(ctx, key, "sf", "h"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	steps := []struct {
		depth     int
		nodes     int64
		wantDepth int
	}{
		{20, 1000, 20},
		{18, 5000, 20}, // shallower: ignored
		{20, 500, 20},  // same depth, fewer nodes: ignored
		{25, 9000, 25},
	}
	for _, st := range steps {
		if err := s.CacheAnalysis(ctx, key, "sf", "h", CacheEntry{Depth: st.depth, Nodes: st.nodes, Lines: []byte(`[]`)}); err != nil {
			t.Fatal(err)
		}
		got, err := s.CachedAnalysis(ctx, key, "sf", "h")
		if err != nil {
			t.Fatal(err)
		}
		if got.Depth != st.wantDepth {
			t.Errorf("after caching depth %d: cached depth = %d, want %d", st.depth, got.Depth, st.wantDepth)
		}
	}
	// Other settings hash and other engine are separate entries.
	if _, err := s.CachedAnalysis(ctx, key, "sf", "other"); !errors.Is(err, ErrNotFound) {
		t.Errorf("other settings hash: err = %v", err)
	}
	if _, err := s.CachedAnalysis(ctx, key, "lc0", "h"); !errors.Is(err, ErrNotFound) {
		t.Errorf("other engine: err = %v", err)
	}
}

func TestGames(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	elo := 2500
	g := Game{Source: "lichess", SourceID: "abc123", PGN: "1. e4 *", White: "A", Black: "B", WhiteElo: &elo, Result: "*"}
	id, err := s.SaveGame(ctx, g)
	if err != nil {
		t.Fatal(err)
	}
	// Same source id: updated in place, same id.
	g.Result = "1-0"
	id2, err := s.SaveGame(ctx, g)
	if err != nil || id2 != id {
		t.Fatalf("re-save: id %d, %v; want %d", id2, err, id)
	}
	if _, err := s.SaveGame(ctx, Game{Source: "pgn", SourceID: "h1", PGN: "1. d4 *"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveGame(ctx, Game{Source: "bogus", SourceID: "x", PGN: "*"}); err == nil {
		t.Error("accepted an unknown source")
	}

	list, err := s.Games(ctx, 10)
	if err != nil || len(list) != 2 {
		t.Fatalf("Games = %v, %v", list, err)
	}
	if list[0].PGN != "" {
		t.Error("list should not include PGNs")
	}

	if err := s.SetGameAnalysis(ctx, id, []byte(`{"evals":[]}`)); err != nil {
		t.Fatal(err)
	}
	got, err := s.Game(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Result != "1-0" || got.PGN != "1. e4 *" || !got.Analyzed || got.Analysis == nil || *got.WhiteElo != 2500 || got.BlackElo != nil {
		t.Errorf("Game = %+v", got)
	}

	if err := s.DeleteGame(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Game(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Errorf("after delete: err = %v", err)
	}
	if err := s.DeleteGame(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete twice: err = %v", err)
	}
	if err := s.SetGameAnalysis(ctx, id, []byte(`{}`)); !errors.Is(err, ErrNotFound) {
		t.Errorf("analysis on missing game: err = %v", err)
	}
}

func TestRepertoires(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	id, err := s.CreateRepertoire(ctx, "Najdorf", "black")
	if err != nil {
		t.Fatal(err)
	}
	moves := []RepMove{
		{FromKey: "S", UCI: "e2e4", SAN: "e4", ToKey: "A"},                   // opponent
		{FromKey: "A", UCI: "c7c5", SAN: "c5", ToKey: "B", IsUserMove: true}, // first user move: main
		{FromKey: "A", UCI: "e7e5", SAN: "e5", ToKey: "C", IsUserMove: true}, // alternative
	}
	n, err := s.AddRepertoireMoves(ctx, id, moves)
	if err != nil || n != 3 {
		t.Fatalf("added %d, %v", n, err)
	}
	if n, err := s.AddRepertoireMoves(ctx, id, moves[:1]); err != nil || n != 0 {
		t.Fatalf("duplicate: added %d, %v", n, err)
	}
	if _, err := s.AddRepertoireMoves(ctx, 999, moves); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown repertoire: err = %v", err)
	}

	main := func() string {
		all, err := s.RepertoireMoves(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		out := ""
		for _, m := range all {
			if m.IsMain {
				out += m.UCI
			}
		}
		return out
	}
	if got := main(); got != "c7c5" {
		t.Fatalf("main = %q, want c7c5", got)
	}
	if err := s.SetRepertoireMain(ctx, id, "A", "e7e5"); err != nil {
		t.Fatal(err)
	}
	if got := main(); got != "e7e5" {
		t.Errorf("main = %q, want e7e5", got)
	}
	if err := s.SetRepertoireMain(ctx, id, "S", "e2e4"); err == nil {
		t.Error("an opponent move became main")
	}
	if err := s.SetRepertoireComment(ctx, id, "A", "c7c5", "Najdorf!"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetRepertoireComment(ctx, id, "A", "zzzz", "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("comment on missing move: err = %v", err)
	}

	// NAGs: set, kept by a re-import, filled by one when empty.
	nagsOf := func(uci string) []int {
		all, err := s.RepertoireMoves(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range all {
			if m.UCI == uci {
				return m.NAGs
			}
		}
		t.Fatalf("no move %s", uci)
		return nil
	}
	if got := nagsOf("e2e4"); got == nil || len(got) != 0 {
		t.Errorf("default NAGs = %#v, want empty non-nil", got)
	}
	if err := s.SetRepertoireNAGs(ctx, id, "A", "c7c5", []int{1, 14}); err != nil {
		t.Fatal(err)
	}
	if got := nagsOf("c7c5"); !slices.Equal(got, []int{1, 14}) {
		t.Errorf("NAGs = %v, want [1 14]", got)
	}
	reimport := []RepMove{
		{FromKey: "A", UCI: "c7c5", SAN: "c5", ToKey: "B", IsUserMove: true, NAGs: []int{3}},
		{FromKey: "S", UCI: "e2e4", SAN: "e4", ToKey: "A", NAGs: []int{5}},
	}
	if n, err := s.AddRepertoireMoves(ctx, id, reimport); err != nil || n != 0 {
		t.Fatalf("re-import: added %d, %v", n, err)
	}
	if got := nagsOf("c7c5"); !slices.Equal(got, []int{1, 14}) {
		t.Errorf("re-import overwrote NAGs: %v", got)
	}
	if got := nagsOf("e2e4"); !slices.Equal(got, []int{5}) {
		t.Errorf("re-import didn't fill empty NAGs: %v", got)
	}
	if err := s.SetRepertoireNAGs(ctx, id, "A", "c7c5", nil); err != nil {
		t.Fatal(err)
	}
	if got := nagsOf("c7c5"); len(got) != 0 {
		t.Errorf("cleared NAGs = %v", got)
	}
	if err := s.SetRepertoireNAGs(ctx, id, "A", "zzzz", []int{1}); !errors.Is(err, ErrNotFound) {
		t.Errorf("NAGs on missing move: err = %v", err)
	}

	// Deleting the main move promotes the remaining one.
	n, err = s.DeleteRepertoireMoves(ctx, id, func(all []RepMove) []RepMove {
		for _, m := range all {
			if m.UCI == "e7e5" {
				return []RepMove{m}
			}
		}
		return nil
	})
	if err != nil || n != 1 {
		t.Fatalf("deleted %d, %v", n, err)
	}
	if got := main(); got != "c7c5" {
		t.Errorf("main after delete = %q, want c7c5", got)
	}

	if err := s.RenameRepertoire(ctx, id, "Sicilian"); err != nil {
		t.Fatal(err)
	}
	reps, err := s.Repertoires(ctx)
	if err != nil || len(reps) != 1 || reps[0].Name != "Sicilian" || reps[0].MoveCount != 2 || reps[0].Color != "black" {
		t.Fatalf("Repertoires = %+v, %v", reps, err)
	}
	if err := s.DeleteRepertoire(ctx, id); err != nil {
		t.Fatal(err)
	}
	if all, _ := s.RepertoireMoves(ctx, id); len(all) != 0 {
		t.Errorf("moves survived their repertoire: %v", all)
	}
	if _, err := s.Repertoire(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted repertoire: err = %v", err)
	}
	if _, err := s.CreateRepertoire(ctx, "x", "green"); err == nil {
		t.Error("accepted an invalid color")
	}
}

func TestReviewStats(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	id, err := s.CreateRepertoire(ctx, "R", "white")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddRepertoireMoves(ctx, id, []RepMove{
		{FromKey: "S", UCI: "e2e4", SAN: "e4", ToKey: "A", IsUserMove: true},
		{FromKey: "A", UCI: "e7e5", SAN: "e5", ToKey: "B"},
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	steps := []struct {
		correct              bool
		attempts, fails, str int
	}{
		{true, 1, 0, 1},
		{true, 2, 0, 2},
		{false, 3, 1, 0},
		{true, 4, 1, 1},
	}
	for i, st := range steps {
		got, err := s.RecordReview(ctx, id, "S", st.correct, "e2e4", now.Add(time.Duration(i)*time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		if got.Attempts != st.attempts || got.Failures != st.fails || got.Streak != st.str || *got.LastCorrect != st.correct {
			t.Errorf("step %d: %+v", i, got)
		}
	}
	// Positions where the user has no move can't be reviewed.
	if _, err := s.RecordReview(ctx, id, "A", true, "", now); !errors.Is(err, ErrNotFound) {
		t.Errorf("opponent position: err = %v", err)
	}
	stats, err := s.ReviewStats(ctx, id)
	if err != nil || len(stats) != 1 || *stats[0].LastReviewedAt != now.Add(3*time.Minute).Unix() {
		t.Fatalf("stats = %+v, %v", stats, err)
	}
	// Scheduled by FSRS: due at least a day after the last review.
	st := stats[0]
	if st.DueAt == nil || st.Stability == nil || st.Difficulty == nil || st.IntervalDays == nil ||
		*st.DueAt < *st.LastReviewedAt+86400 || *st.DueAt != *st.LastReviewedAt+int64(*st.IntervalDays)*86400 {
		t.Errorf("scheduling = due %v, interval %v, S %v, D %v", st.DueAt, st.IntervalDays, st.Stability, st.Difficulty)
	}
	// Reviews days apart: a success pushes the due date further than a failure.
	later := now.Add(10 * 24 * time.Hour)
	good, err := s.RecordReview(ctx, id, "S", true, "e2e4", later)
	if err != nil {
		t.Fatal(err)
	}
	bad, err := s.RecordReview(ctx, id, "S", false, "a2a3", later.Add(time.Duration(*good.IntervalDays)*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if *bad.IntervalDays >= *good.IntervalDays || *bad.Stability >= *good.Stability {
		t.Errorf("after a miss: interval %v, S %v; before: %v, %v", *bad.IntervalDays, *bad.Stability, *good.IntervalDays, *good.Stability)
	}
	var logged int
	if err := s.db.QueryRow(`SELECT count(*) FROM review_log WHERE repertoire_id = ?`, id).Scan(&logged); err != nil || logged != 6 {
		t.Errorf("log rows = %d, %v", logged, err)
	}
	// Deleting the repertoire deletes its stats and log.
	if err := s.DeleteRepertoire(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT count(*) FROM review_log`).Scan(&logged); err != nil || logged != 0 {
		t.Errorf("log rows after delete = %d, %v", logged, err)
	}
}

func TestPlayerBooks(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	moves := []BookMove{
		{FromKey: "S", UCI: "e2e4", SAN: "e4", ToKey: "A", Games: 10, Wins: 6, Draws: 2, Losses: 2},
		{FromKey: "A", UCI: "c7c5", SAN: "c5", ToKey: "B", Games: 4, Wins: 3, Draws: 0, Losses: 1},
	}
	id, err := s.CreatePlayerBook(ctx, PlayerBook{Source: "lichess", Username: "alice", Color: "white", Games: 10, MaxPlies: 30, Speeds: "blitz,rapid"}, moves)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreatePlayerBook(ctx, PlayerBook{Source: "fics", Username: "x", Color: "white", Games: 1, MaxPlies: 1}, nil); err == nil {
		t.Error("accepted an unknown source")
	}
	books, err := s.PlayerBooks(ctx)
	if err != nil || len(books) != 1 || books[0].Username != "alice" || books[0].MoveCount != 2 || books[0].Speeds != "blitz,rapid" {
		t.Fatalf("books = %+v, %v", books, err)
	}
	got, err := s.PlayerBookMoves(ctx, id)
	if err != nil || len(got) != 2 {
		t.Fatalf("moves = %+v, %v", got, err)
	}
	if _, err := s.PlayerBookMoves(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing book: err = %v", err)
	}
	if err := s.DeletePlayerBook(ctx, id); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM player_book_moves`).Scan(&n); err != nil || n != 0 {
		t.Errorf("moves left after delete: %d, %v", n, err)
	}
}
