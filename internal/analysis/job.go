package analysis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/Zetsumeii/chesslab/internal/engine"
	"github.com/Zetsumeii/chesslab/internal/uci"
)

// MaxJobPositions bounds a full-game analysis request.
const MaxJobPositions = 1000

// JobRequest asks for every position of a game to be analyzed with a
// fixed limit.
type JobRequest struct {
	ReqID  int64
	Engine string
	Limit  uci.Limit
	FENs   []string // positions in game order
	GameID int64    // if > 0, the result is saved on this game
}

// Eval is one analyzed position, from White's point of view.
type Eval struct {
	Score *Score   `json:"score,omitempty"` // nil if the engine gave no score
	Best  string   `json:"best"`
	Depth int      `json:"depth"`
	PV    []string `json:"pv,omitempty"`
}

// GameAnalysis is the stored result of a full-game analysis.
type GameAnalysis struct {
	Engine string `json:"engine"`
	Limit  struct {
		Type  string `json:"type"`
		Value int    `json:"value"`
	} `json:"limit"`
	Evals []Eval `json:"evals"`
}

// JobProgressMsg reports one analyzed position.
type JobProgressMsg struct {
	Type   string `json:"type"` // "job_progress"
	ReqID  int64  `json:"req_id"`
	Index  int    `json:"index"`
	Total  int    `json:"total"`
	Cached bool   `json:"cached,omitempty"`
	Eval
}

// JobDoneMsg ends a job: status is "done", "cancelled" or "error".
type JobDoneMsg struct {
	Type    string `json:"type"` // "job_done"
	ReqID   int64  `json:"req_id"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}

// GameStore saves full-game analysis results.
type GameStore interface {
	SetGameAnalysis(ctx context.Context, id int64, analysis []byte) error
}

// Jobs runs full-game analyses.
type Jobs struct {
	engines []*engine.Engine
	cache   Cache
	games   GameStore
	log     *slog.Logger
}

// NewJobs returns a job runner. cache and games may be nil.
func NewJobs(engines []*engine.Engine, cache Cache, games GameStore, log *slog.Logger) *Jobs {
	return &Jobs{engines: engines, cache: cache, games: games, log: log}
}

// Validate checks a request before it is run.
func (j *Jobs) Validate(req JobRequest) (*engine.Engine, error) {
	var eng *engine.Engine
	for _, e := range j.engines {
		if e.Def().ID == req.Engine {
			eng = e
		}
	}
	if eng == nil {
		return nil, fmt.Errorf("unknown engine %q", req.Engine)
	}
	switch req.Limit.Kind {
	case "depth", "nodes", "movetime":
		if req.Limit.Value <= 0 {
			return nil, errors.New("limit value must be > 0")
		}
	default:
		return nil, fmt.Errorf("invalid limit type %q for a game analysis", req.Limit.Kind)
	}
	if len(req.FENs) == 0 || len(req.FENs) > MaxJobPositions {
		return nil, fmt.Errorf("want 1 to %d positions", MaxJobPositions)
	}
	for i, fen := range req.FENs {
		if _, err := SideToMove(fen); err != nil {
			return nil, fmt.Errorf("position %d: %w", i, err)
		}
	}
	return eng, nil
}

// Run analyzes every position, sending a JobProgressMsg for each and a
// JobDoneMsg at the end. Cached results deep enough for the limit are
// reused. It returns when done or when ctx is cancelled.
func (j *Jobs) Run(ctx context.Context, eng *engine.Engine, req JobRequest, send func(any)) {
	done := func(status, msg string) {
		send(JobDoneMsg{Type: "job_done", ReqID: req.ReqID, Status: status, Message: msg})
	}
	result := GameAnalysis{Engine: req.Engine, Evals: make([]Eval, len(req.FENs))}
	result.Limit.Type, result.Limit.Value = req.Limit.Kind, req.Limit.Value

	for i, fen := range req.FENs {
		ev, cached, err := j.analyze(ctx, eng, fen, req.Limit)
		if ctx.Err() != nil {
			done("cancelled", "")
			return
		}
		if err != nil {
			done("error", fmt.Sprintf("position %d: %v", i, err))
			return
		}
		result.Evals[i] = ev
		send(JobProgressMsg{Type: "job_progress", ReqID: req.ReqID, Index: i, Total: len(req.FENs), Cached: cached, Eval: ev})
	}

	if req.GameID > 0 && j.games != nil {
		b, err := json.Marshal(result)
		if err == nil {
			sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			err = j.games.SetGameAnalysis(sctx, req.GameID, b)
			cancel()
		}
		if err != nil {
			j.log.Error("save game analysis", "game", req.GameID, "err", err)
		}
	}
	done("done", "")
}

// analyze evaluates one position, from the cache if possible. A search
// preempted by live analysis on the same engine is retried.
func (j *Jobs) analyze(ctx context.Context, eng *engine.Engine, fen string, limit uci.Limit) (Eval, bool, error) {
	side, _ := SideToMove(fen)
	black := side == 'b'
	cache := newCacheRef(j.cache, j.log, fen, eng)
	if lines, entry, ok := cache.load(ctx); ok && satisfies(entry, limit) {
		return evalOf(lines[0], bestMoveOf(lines)), true, nil
	}
	const maxAttempts = 5
	for attempt := 1; ; attempt++ {
		latest := make(map[int]uci.Info)
		bm, err := eng.AnalyzeLimit(ctx, fen, limit, func(info uci.Info) {
			if info.HasScore {
				latest[info.MultiPV] = info
			}
		})
		if err == nil {
			cache.save(latest, black)
			ev := Eval{Best: bm.Move}
			if best, ok := latest[1]; ok {
				ev = evalOf(infoMsg(0, "", best, black), bm.Move)
			}
			return ev, false, nil
		}
		if ctx.Err() != nil || !errors.Is(err, context.Canceled) || attempt == maxAttempts {
			return Eval{}, false, err
		}
		// Preempted by another request on this engine: try again.
	}
}

func evalOf(line InfoMsg, best string) Eval {
	score := line.Score
	pv := line.PV
	if len(pv) > 8 {
		pv = pv[:8]
	}
	return Eval{Score: &score, Best: best, Depth: line.Depth, PV: pv}
}
