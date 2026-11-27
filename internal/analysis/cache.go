package analysis

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/Zetsumeii/chesslab/internal/engine"
	"github.com/Zetsumeii/chesslab/internal/store"
	"github.com/Zetsumeii/chesslab/internal/uci"
)

// Cache stores the best known analysis per position, engine and settings.
type Cache interface {
	CachedAnalysis(ctx context.Context, positionKey, engineID, settingsHash string) (store.CacheEntry, error)
	CacheAnalysis(ctx context.Context, positionKey, engineID, settingsHash string, e store.CacheEntry) error
}

// PositionKey is the first four FEN fields (placement, side to move,
// castling, en passant), without the move counters, so transpositions
// share a key.
func PositionKey(fen string) string {
	f := strings.Fields(fen)
	if len(f) > 4 {
		f = f[:4]
	}
	return strings.Join(f, " ")
}

// cacheRef addresses one cache entry. A nil cache disables caching.
type cacheRef struct {
	cache    Cache
	log      *slog.Logger
	key      string
	engineID string
	hash     string
}

func newCacheRef(c Cache, log *slog.Logger, fen string, e *engine.Engine) cacheRef {
	if c == nil {
		return cacheRef{}
	}
	return cacheRef{cache: c, log: log, key: PositionKey(fen), engineID: e.Def().ID, hash: e.SettingsHash()}
}

// load returns the cached lines (marked as cached), if any.
func (r cacheRef) load(ctx context.Context) ([]InfoMsg, store.CacheEntry, bool) {
	if r.cache == nil {
		return nil, store.CacheEntry{}, false
	}
	entry, err := r.cache.CachedAnalysis(ctx, r.key, r.engineID, r.hash)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			r.log.Error("read analysis cache", "err", err)
		}
		return nil, store.CacheEntry{}, false
	}
	var lines []InfoMsg
	if err := json.Unmarshal(entry.Lines, &lines); err != nil || len(lines) == 0 {
		return nil, store.CacheEntry{}, false
	}
	for i := range lines {
		lines[i].Type, lines[i].Engine, lines[i].Cached = "info", r.engineID, true
	}
	return lines, entry, true
}

// save stores the latest lines of a search (scores still from the side to
// move's point of view). The store keeps the entry only if it is deeper.
func (r cacheRef) save(latest map[int]uci.Info, blackToMove bool) {
	best, ok := latest[1]
	if r.cache == nil || !ok {
		return
	}
	lines := make([]InfoMsg, 0, len(latest))
	for _, info := range latest {
		lines = append(lines, infoMsg(0, r.engineID, info, blackToMove))
	}
	sort.Slice(lines, func(i, j int) bool { return lines[i].MultiPV < lines[j].MultiPV })
	b, err := json.Marshal(lines)
	if err != nil {
		return
	}
	// The search context may already be cancelled; the write must still happen.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	entry := store.CacheEntry{Depth: best.Depth, Nodes: best.Nodes, TimeMS: best.TimeMS, Lines: b}
	if err := r.cache.CacheAnalysis(ctx, r.key, r.engineID, r.hash, entry); err != nil {
		r.log.Error("write analysis cache", "err", err)
	}
}

// satisfies reports whether a cached result is at least as deep as a
// search with limit would be, so the engine needn't run.
func satisfies(e store.CacheEntry, limit uci.Limit) bool {
	switch limit.Kind {
	case "depth":
		return e.Depth >= limit.Value
	case "nodes":
		return e.Nodes >= int64(limit.Value)
	case "movetime":
		return e.TimeMS >= int64(limit.Value)
	}
	return false // infinite: always search further
}

// bestMoveOf is the first move of the best cached line.
func bestMoveOf(lines []InfoMsg) string {
	for _, l := range lines {
		if l.MultiPV == 1 && len(l.PV) > 0 {
			return l.PV[0]
		}
	}
	return "(none)"
}
