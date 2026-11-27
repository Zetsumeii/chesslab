package analysis

import (
	"context"
	"errors"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/Zetsumeii/chesslab/internal/engine"
	"github.com/Zetsumeii/chesslab/internal/uci"
)

// MoveProb is a move and the probability (in %) the engine's network
// gives it. For Maia networks, that is how likely a human of the network's
// rating is to play it.
type MoveProb struct {
	UCI string  `json:"uci"`
	P   float64 `json:"p"`
}

// PolicyMsg carries an engine's move probabilities for a position.
type PolicyMsg struct {
	Type   string     `json:"type"` // "policy"
	ReqID  int64      `json:"req_id"`
	Engine string     `json:"engine"`
	Moves  []MoveProb `json:"moves"`
}

// lc0 with VerboseMoveStats prints, before bestmove, one line per move:
// "e2e4  (322 ) N:  12 (+ 0) (P: 21.53%) (WL: ...) ...", then a "node" line.
var policyLine = regexp.MustCompile(`^([a-h][1-8][a-h][1-8][qrbn]?)\s+\(\s*\d+\s*\)\s+N:.*?\(P:\s*([0-9.]+)\s*%\)`)

// ParsePolicy reads a move probability from an "info string" text.
func ParsePolicy(text string) (MoveProb, bool) {
	m := policyLine.FindStringSubmatch(text)
	if m == nil {
		return MoveProb{}, false
	}
	p, err := strconv.ParseFloat(m[2], 64)
	if err != nil || p < 0 || p > 100 {
		return MoveProb{}, false
	}
	return MoveProb{UCI: m[1], P: p}, true
}

// policy collects move probabilities during a search; later lines for a
// move replace earlier ones.
type policy map[string]float64

func (p policy) add(text string) {
	if mp, ok := ParsePolicy(text); ok {
		p[mp.UCI] = mp.P
	}
}

// sorted returns the moves by decreasing probability.
func (p policy) sorted() []MoveProb {
	out := make([]MoveProb, 0, len(p))
	for u, v := range p {
		out = append(out, MoveProb{UCI: u, P: v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].P != out[j].P {
			return out[i].P > out[j].P
		}
		return out[i].UCI < out[j].UCI
	})
	return out
}

// reportsPolicy tells whether the engine is set up to print move
// probabilities (lc0's VerboseMoveStats option).
func reportsPolicy(e *engine.Engine) bool {
	for k, v := range e.Def().ExtraOptions {
		if strings.EqualFold(k, "VerboseMoveStats") && strings.EqualFold(v, "true") {
			return true
		}
	}
	return false
}

// ErrNoPolicy means the engine doesn't report move probabilities.
var ErrNoPolicy = errors.New("this engine doesn't report move probabilities: turn on its VerboseMoveStats option (lc0)")

// Policy runs the engine on fen and returns its move probabilities. It
// uses the engine's limit (Maia: nodes 1); an infinite limit becomes one
// second.
func Policy(ctx context.Context, e *engine.Engine, fen string) ([]MoveProb, error) {
	if !reportsPolicy(e) {
		return nil, ErrNoPolicy
	}
	if _, err := SideToMove(fen); err != nil {
		return nil, err
	}
	limit := e.Limit()
	if limit.Kind == "infinite" {
		limit = uci.Limit{Kind: "movetime", Value: 1000}
	}
	p := policy{}
	if _, err := e.AnalyzeLimit(ctx, fen, limit, func(info uci.Info) {
		if info.Text != "" {
			p.add(info.Text)
		}
	}); err != nil {
		return nil, err
	}
	return p.sorted(), nil
}
