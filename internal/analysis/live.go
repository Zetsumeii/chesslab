// Package analysis runs engines on positions and streams their results.
package analysis

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/Zetsumeii/chesslab/internal/engine"
	"github.com/Zetsumeii/chesslab/internal/uci"
)

// DefaultInterval is the minimum time between two info batches sent for
// one engine (about 10 per second).
const DefaultInterval = 100 * time.Millisecond

// Score is a score from White's point of view, as sent to the frontend:
// {"cp":35} or {"mate":-3}, plus "bound" when it isn't exact.
type Score struct {
	CP    *int      `json:"cp,omitempty"`
	Mate  *int      `json:"mate,omitempty"`
	Bound uci.Bound `json:"bound,omitempty"`
}

// InfoMsg is one analysis line of one engine.
type InfoMsg struct {
	Type     string   `json:"type"` // "info"
	ReqID    int64    `json:"req_id"`
	Engine   string   `json:"engine"`
	MultiPV  int      `json:"multipv"`
	Depth    int      `json:"depth"`
	SelDepth int      `json:"seldepth,omitempty"`
	Score    Score    `json:"score"`
	WDL      *[3]int  `json:"wdl,omitempty"` // White's point of view
	Nodes    int64    `json:"nodes"`
	NPS      int64    `json:"nps"`
	TimeMS   int64    `json:"time"`
	PV       []string `json:"pv"`
	Cached   bool     `json:"cached,omitempty"`
}

// BestMoveMsg ends an engine's search on a position.
type BestMoveMsg struct {
	Type   string `json:"type"` // "bestmove"
	ReqID  int64  `json:"req_id"`
	Engine string `json:"engine"`
	Move   string `json:"move"`
	Ponder string `json:"ponder,omitempty"`
	Cached bool   `json:"cached,omitempty"`
}

// ErrorMsg reports a failure, for one engine or the whole request.
type ErrorMsg struct {
	Type    string `json:"type"` // "error"
	ReqID   int64  `json:"req_id,omitempty"`
	Engine  string `json:"engine,omitempty"`
	Message string `json:"message"`
}

// NewError builds an ErrorMsg.
func NewError(reqID int64, engineID, msg string) ErrorMsg {
	return ErrorMsg{Type: "error", ReqID: reqID, Engine: engineID, Message: msg}
}

// Live is the live analysis of one client: each Analyze call cancels the
// previous one and starts the requested engines on the new position.
type Live struct {
	engines  []*engine.Engine
	cache    Cache
	log      *slog.Logger
	send     func(msg any)
	interval time.Duration

	mu     sync.Mutex
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// NewLive returns a session using engines. cache may be nil. send is
// called concurrently from several goroutines and must be safe for that.
func NewLive(engines []*engine.Engine, cache Cache, log *slog.Logger, send func(msg any)) *Live {
	return &Live{engines: engines, cache: cache, log: log, send: send, interval: DefaultInterval}
}

// Analyze starts analyzing fen with the engines listed in ids (all enabled
// engines when ids is empty). Results are tagged with reqID.
func (l *Live) Analyze(reqID int64, fen string, ids []string) error {
	side, err := SideToMove(fen)
	if err != nil {
		return err
	}
	selected, err := l.selectEngines(ids)
	if err != nil {
		return err
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cancel != nil {
		l.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	l.cancel = cancel
	for _, e := range selected {
		l.wg.Go(func() { l.run(ctx, reqID, fen, side == 'b', e) })
	}
	return nil
}

func (l *Live) selectEngines(ids []string) ([]*engine.Engine, error) {
	if len(ids) == 0 {
		var out []*engine.Engine
		for _, e := range l.engines {
			if e.Def().Enabled {
				out = append(out, e)
			}
		}
		return out, nil
	}
	out := make([]*engine.Engine, 0, len(ids))
	for _, id := range ids {
		i := slices.IndexFunc(l.engines, func(e *engine.Engine) bool { return e.Def().ID == id })
		if i < 0 {
			return nil, fmt.Errorf("unknown engine %q", id)
		}
		if !slices.Contains(out, l.engines[i]) {
			out = append(out, l.engines[i])
		}
	}
	return out, nil
}

func (l *Live) run(ctx context.Context, reqID int64, fen string, blackToMove bool, e *engine.Engine) {
	id := e.Def().ID
	cache := newCacheRef(l.cache, l.log, fen, e)
	// Show the best known result right away; skip the engine if it's
	// already as deep as the configured limit.
	if lines, entry, ok := cache.load(ctx); ok {
		for _, m := range lines {
			m.ReqID = reqID
			l.send(m)
		}
		// Engines reporting move probabilities run anyway: those aren't cached.
		if satisfies(entry, e.Limit()) && !reportsPolicy(e) {
			l.send(BestMoveMsg{Type: "bestmove", ReqID: reqID, Engine: id, Move: bestMoveOf(lines), Cached: true})
			return
		}
	}

	th := newThrottle(l.interval, func(infos []uci.Info) {
		for _, info := range infos {
			l.send(infoMsg(reqID, id, info, blackToMove))
		}
	})
	latest := make(map[int]uci.Info) // onInfo runs in this goroutine
	probs := policy{}
	bm, err := e.Analyze(ctx, fen, func(info uci.Info) {
		if info.Text != "" {
			probs.add(info.Text)
			return
		}
		if info.HasScore {
			latest[info.MultiPV] = info
			th.add(info)
		}
	})
	cache.save(latest, blackToMove) // also after a stop: infinite searches end that way
	// Cancelled: a newer position, a stop, or the engine's settings changed
	// (the client re-requests). Either way, nobody wants this result.
	stale := ctx.Err() != nil || errors.Is(err, context.Canceled)
	th.close(!stale)
	switch {
	case stale:
	case err != nil:
		l.send(NewError(reqID, id, err.Error()))
	default:
		if len(probs) > 0 {
			l.send(PolicyMsg{Type: "policy", ReqID: reqID, Engine: id, Moves: probs.sorted()})
		}
		l.send(BestMoveMsg{Type: "bestmove", ReqID: reqID, Engine: id, Move: bm.Move, Ponder: bm.Ponder})
	}
}

// Stop cancels the current analysis.
func (l *Live) Stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cancel != nil {
		l.cancel()
		l.cancel = nil
	}
}

// Close stops the analysis and waits for its goroutines to finish.
func (l *Live) Close() {
	l.Stop()
	l.wg.Wait()
}

// infoMsg converts an engine line to White's point of view.
func infoMsg(reqID int64, engineID string, i uci.Info, blackToMove bool) InfoMsg {
	s := i.Score
	wdl := i.WDL
	if blackToMove {
		s = s.Negate()
		if wdl != nil {
			wdl = &[3]int{wdl[2], wdl[1], wdl[0]}
		}
	}
	score := Score{Bound: s.Bound}
	if s.IsMate() {
		score.Mate = &s.Mate
	} else {
		score.CP = &s.CP
	}
	pv := i.PV
	if pv == nil {
		pv = []string{}
	}
	return InfoMsg{
		Type: "info", ReqID: reqID, Engine: engineID,
		MultiPV: i.MultiPV, Depth: i.Depth, SelDepth: i.SelDepth,
		Score: score, WDL: wdl, Nodes: i.Nodes, NPS: i.NPS, TimeMS: i.TimeMS, PV: pv,
	}
}
