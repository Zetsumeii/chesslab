package analysis

import (
	"encoding/json"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/Zetsumeii/chesslab/internal/engine"
	"github.com/Zetsumeii/chesslab/internal/uci"
	"github.com/Zetsumeii/chesslab/internal/uci/ucitest"
)

const startFEN = "rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - 0 1"

var fakeEngine string

func TestMain(m *testing.M) { ucitest.Main(m, &fakeEngine) }

func TestSideToMove(t *testing.T) {
	tests := []struct {
		fen  string
		want byte
		ok   bool
	}{
		{startFEN, 'w', true},
		{"rnbqkbnr/pppppppp/8/8/4P3/8/PPPP1PPP/RNBQKBNR b KQkq e3 0 1", 'b', true},
		{"8/8/8/8/8/8/8/K6k w - -", 'w', true},
		{"r3k2r/8/8/8/8/8/8/R3K2R w HAha - 0 1", 'w', true},
		{"rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - 0", 0, false},
		{"rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP w KQkq - 0 1", 0, false},
		{"rnbqkbnr/pppppppp/9/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - 0 1", 0, false},
		{"rnbqkbnr/ppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - 0 1", 0, false},
		{"rnbqkbnx/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - 0 1", 0, false},
		{"rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR x KQkq - 0 1", 0, false},
		{"rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkz - 0 1", 0, false},
		{"rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq e4 0 1", 0, false},
		{"rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - 0 1\nquit", 0, false},
		{"rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - x 1", 0, false},
		{"", 0, false},
	}
	for _, tt := range tests {
		got, err := SideToMove(tt.fen)
		if (err == nil) != tt.ok || got != tt.want {
			t.Errorf("SideToMove(%q) = %q, %v", tt.fen, got, err)
		}
	}
}

func TestInfoMsgNormalizesToWhite(t *testing.T) {
	tests := []struct {
		name        string
		score       uci.Score
		blackToMove bool
		want        string
	}{
		{"white cp", uci.Score{CP: 35}, false, `{"cp":35}`},
		{"black cp", uci.Score{CP: 35}, true, `{"cp":-35}`},
		{"zero cp", uci.Score{}, false, `{"cp":0}`},
		{"black mate", uci.Score{Mate: 2}, true, `{"mate":-2}`},
		{"black bound", uci.Score{CP: 10, Bound: uci.BoundLower}, true, `{"cp":-10,"bound":"upper"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := infoMsg(1, "sf", uci.Info{HasScore: true, Score: tt.score, WDL: &[3]int{600, 300, 100}}, tt.blackToMove)
			b, _ := json.Marshal(m.Score)
			if string(b) != tt.want {
				t.Errorf("score = %s, want %s", b, tt.want)
			}
			wantWDL := [3]int{600, 300, 100}
			if tt.blackToMove {
				wantWDL = [3]int{100, 300, 600}
			}
			if *m.WDL != wantWDL {
				t.Errorf("wdl = %v, want %v", *m.WDL, wantWDL)
			}
			if m.PV == nil {
				t.Error("pv must serialize as [] not null")
			}
		})
	}
}

func TestThrottleCoalesces(t *testing.T) {
	var mu sync.Mutex
	var batches [][]uci.Info
	th := newThrottle(50*time.Millisecond, func(b []uci.Info) {
		mu.Lock()
		batches = append(batches, b)
		mu.Unlock()
	})
	th.add(uci.Info{MultiPV: 1, Depth: 1}) // emitted immediately
	for d := 2; d <= 20; d++ {
		th.add(uci.Info{MultiPV: 2, Depth: d})
		th.add(uci.Info{MultiPV: 1, Depth: d})
	}
	time.Sleep(120 * time.Millisecond)
	th.add(uci.Info{MultiPV: 1, Depth: 21})
	th.close(true)
	th.add(uci.Info{MultiPV: 1, Depth: 22}) // ignored after close

	mu.Lock()
	defer mu.Unlock()
	if len(batches) != 3 {
		t.Fatalf("got %d batches, want 3: %+v", len(batches), batches)
	}
	mid := batches[1]
	if len(mid) != 2 || mid[0].MultiPV != 1 || mid[0].Depth != 20 || mid[1].MultiPV != 2 || mid[1].Depth != 20 {
		t.Errorf("coalesced batch = %+v, want latest of each multipv, sorted", mid)
	}
	if last := batches[2]; len(last) != 1 || last[0].Depth != 21 {
		t.Errorf("final flush = %+v", last)
	}
}

func TestThrottleCloseWithoutFlush(t *testing.T) {
	n := 0
	th := newThrottle(time.Hour, func([]uci.Info) { n++ })
	th.add(uci.Info{MultiPV: 1})
	th.add(uci.Info{MultiPV: 1})
	th.close(false)
	if n != 1 {
		t.Fatalf("emitted %d batches, want 1", n)
	}
}

// collector records messages sent by a Live session.
type collector struct {
	mu   sync.Mutex
	msgs []any
	got  chan struct{}
}

func newCollector() *collector { return &collector{got: make(chan struct{}, 1000)} }

func (c *collector) send(m any) {
	c.mu.Lock()
	c.msgs = append(c.msgs, m)
	c.mu.Unlock()
	c.got <- struct{}{}
}

// waitFor waits until pred holds for some message.
func (c *collector) waitFor(t *testing.T, pred func(any) bool) any {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		c.mu.Lock()
		for _, m := range c.msgs {
			if pred(m) {
				c.mu.Unlock()
				return m
			}
		}
		c.mu.Unlock()
		select {
		case <-c.got:
		case <-deadline:
			t.Fatalf("timed out; messages: %+v", c.msgs)
		}
	}
}

func newEngine(t *testing.T, id string, limit engine.LimitType, value int) *engine.Engine {
	t.Helper()
	d := engine.Def{ID: id, Path: fakeEngine, Enabled: true, ArrowColor: "#000000", LimitType: limit, LimitValue: value, MultiPV: 2}
	d.Normalize()
	e := engine.New(d, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(e.Close)
	return e
}

func TestLiveAnalyze(t *testing.T) {
	a := newEngine(t, "a", engine.LimitDepth, 3)
	b := newEngine(t, "b", engine.LimitDepth, 3)
	c := newCollector()
	live := NewLive([]*engine.Engine{a, b}, c.send)
	defer live.Close()

	blackFEN := "rnbqkbnr/pppppppp/8/8/4P3/8/PPPP1PPP/RNBQKBNR b KQkq e3 0 1"
	if err := live.Analyze(7, blackFEN, nil); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b"} {
		c.waitFor(t, func(m any) bool {
			bm, ok := m.(BestMoveMsg)
			return ok && bm.Engine == id && bm.ReqID == 7 && bm.Move == "e2e4"
		})
	}
	info := c.waitFor(t, func(m any) bool { _, ok := m.(InfoMsg); return ok }).(InfoMsg)
	if info.ReqID != 7 || info.Score.CP == nil || *info.Score.CP >= 0 {
		t.Errorf("info = %+v, want req 7 and a negated (White POV) score", info)
	}
}

func TestLiveNewPositionCancelsOld(t *testing.T) {
	e := newEngine(t, "inf", engine.LimitInfinite, 0)
	c := newCollector()
	live := NewLive([]*engine.Engine{e}, c.send)
	defer live.Close()

	if err := live.Analyze(1, startFEN, nil); err != nil {
		t.Fatal(err)
	}
	c.waitFor(t, func(m any) bool { i, ok := m.(InfoMsg); return ok && i.ReqID == 1 })
	if err := live.Analyze(2, startFEN, []string{"inf"}); err != nil {
		t.Fatal(err)
	}
	c.waitFor(t, func(m any) bool { i, ok := m.(InfoMsg); return ok && i.ReqID == 2 })
	live.Close()

	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range c.msgs {
		switch m := m.(type) {
		case BestMoveMsg:
			t.Errorf("unexpected bestmove for a cancelled search: %+v", m)
		case ErrorMsg:
			t.Errorf("unexpected error: %+v", m)
		}
	}
}

func TestLiveReportsEngineErrors(t *testing.T) {
	e := newEngine(t, "x", engine.LimitDepth, 2)
	c := newCollector()
	live := NewLive([]*engine.Engine{e}, c.send)
	defer live.Close()

	if err := live.Analyze(3, ucitest.CrashFEN, nil); err != nil {
		t.Fatal(err)
	}
	c.waitFor(t, func(m any) bool { em, ok := m.(ErrorMsg); return ok && em.Engine == "x" && em.ReqID == 3 })

	// The engine restarts on the next request.
	if err := live.Analyze(4, startFEN, nil); err != nil {
		t.Fatal(err)
	}
	c.waitFor(t, func(m any) bool { bm, ok := m.(BestMoveMsg); return ok && bm.ReqID == 4 })
}

func TestLiveRejectsBadRequests(t *testing.T) {
	live := NewLive([]*engine.Engine{newEngine(t, "a", engine.LimitDepth, 1)}, func(any) {})
	defer live.Close()
	if err := live.Analyze(1, "nonsense", nil); err == nil {
		t.Error("accepted an invalid FEN")
	}
	if err := live.Analyze(1, startFEN, []string{"zzz"}); err == nil {
		t.Error("accepted an unknown engine")
	}
}

func TestLiveSettingsChangeIsSilent(t *testing.T) {
	e := newEngine(t, "inf", engine.LimitInfinite, 0)
	c := newCollector()
	live := NewLive([]*engine.Engine{e}, c.send)
	defer live.Close()

	if err := live.Analyze(1, startFEN, nil); err != nil {
		t.Fatal(err)
	}
	c.waitFor(t, func(m any) bool { _, ok := m.(InfoMsg); return ok })
	d := e.Def()
	d.MultiPV = 1
	e.SetDef(d) // cancels the search from under the session
	d.Enabled = false
	e.SetDef(d) // stops the process
	live.Close()

	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range c.msgs {
		if em, ok := m.(ErrorMsg); ok {
			t.Errorf("unexpected error message: %+v", em)
		}
	}
}
