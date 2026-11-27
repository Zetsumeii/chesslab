package store

import (
	"context"
	"errors"
	"testing"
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
