package engine

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Zetsumeii/chesslab/internal/uci"
	"github.com/Zetsumeii/chesslab/internal/uci/ucitest"
)

const startFEN = "rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - 0 1"

var fakeEngine string

func TestMain(m *testing.M) { ucitest.Main(m, &fakeEngine) }

func newEngine(t *testing.T, mutate func(*Def)) *Engine {
	t.Helper()
	d := Def{
		ID: "fake", Path: fakeEngine, Enabled: true, ArrowColor: "#00ff00",
		LimitType: LimitDepth, LimitValue: 3, MultiPV: 2, Threads: 2, HashMB: 32,
		ExtraOptions: map[string]string{"Backend": "cuda", "NoSuchOption": "x"},
	}
	if mutate != nil {
		mutate(&d)
	}
	d.Normalize()
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	e := New(d, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(e.Close)
	return e
}

func TestAnalyzeUsesDefinition(t *testing.T) {
	e := newEngine(t, nil)
	maxPV := 0
	bm, err := e.Analyze(context.Background(), startFEN, func(i uci.Info) {
		maxPV = max(maxPV, i.MultiPV)
	})
	if err != nil {
		t.Fatal(err)
	}
	if bm.Move != "e2e4" {
		t.Errorf("bestmove = %+v", bm)
	}
	if maxPV != 2 {
		t.Errorf("max multipv = %d, want 2 (MultiPV option not applied?)", maxPV)
	}
}

func TestRestartAfterCrash(t *testing.T) {
	e := newEngine(t, nil)
	if _, err := e.Analyze(context.Background(), ucitest.CrashFEN, nil); !errors.Is(err, uci.ErrExited) {
		t.Fatalf("err = %v, want ErrExited", err)
	}
	if _, err := e.Analyze(context.Background(), startFEN, nil); err != nil {
		t.Fatalf("after crash: %v", err)
	}
}

func TestNewAnalyzePreemptsRunningOne(t *testing.T) {
	e := newEngine(t, func(d *Def) { d.LimitType = LimitInfinite })
	if err := e.Warm(context.Background()); err != nil {
		t.Fatal(err)
	}

	var firstInfos atomic.Int32
	firstErr := make(chan error, 1)
	go func() {
		_, err := e.Analyze(context.Background(), startFEN, func(uci.Info) { firstInfos.Add(1) })
		firstErr <- err
	}()
	for firstInfos.Load() == 0 {
		time.Sleep(time.Millisecond)
	}

	ctx, cancel := context.WithCancel(context.Background())
	secondErr := make(chan error, 1)
	go func() {
		_, err := e.Analyze(ctx, startFEN, func(uci.Info) { cancel() })
		secondErr <- err
	}()

	if err := <-firstErr; !errors.Is(err, context.Canceled) {
		t.Fatalf("first: err = %v, want context.Canceled", err)
	}
	if err := <-secondErr; !errors.Is(err, context.Canceled) {
		t.Fatalf("second: err = %v, want context.Canceled (it ran and was then stopped)", err)
	}
}

func TestMissingBinary(t *testing.T) {
	e := newEngine(t, func(d *Def) { d.Path = "/nonexistent/engine" })
	if _, err := e.Analyze(context.Background(), startFEN, nil); err == nil {
		t.Fatal("expected an error")
	}
}

func TestClosedEngine(t *testing.T) {
	e := newEngine(t, nil)
	e.Close()
	if _, err := e.Analyze(context.Background(), startFEN, nil); err == nil {
		t.Fatal("expected an error after Close")
	}
}

func TestSetDefAppliesWithoutRestart(t *testing.T) {
	e := newEngine(t, func(d *Def) { d.MultiPV = 1 })
	maxPV := func() int {
		n := 0
		if _, err := e.Analyze(context.Background(), startFEN, func(i uci.Info) { n = max(n, i.MultiPV) }); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if got := maxPV(); got != 1 {
		t.Fatalf("multipv = %d, want 1", got)
	}
	e.mu.Lock()
	proc := e.client
	e.mu.Unlock()

	d := e.Def()
	d.MultiPV = 3
	e.SetDef(d)
	if got := maxPV(); got != 3 {
		t.Fatalf("after SetDef: multipv = %d, want 3", got)
	}
	e.mu.Lock()
	same := e.client == proc
	applied := e.applied["MultiPV"]
	e.mu.Unlock()
	if !same {
		t.Error("process was restarted for an option change")
	}
	if applied != "3" {
		t.Errorf("applied MultiPV = %q", applied)
	}
}

func TestDisableStopsProcess(t *testing.T) {
	e := newEngine(t, nil)
	if err := e.Warm(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	proc := e.client
	e.mu.Unlock()
	d := e.Def()
	d.Enabled = false
	e.SetDef(d)
	select {
	case <-proc.Exited():
	case <-time.After(2 * time.Second):
		t.Fatal("process still running after disable")
	}
}

func TestOptionsAndEffectiveThreads(t *testing.T) {
	e := newEngine(t, func(d *Def) { d.Enabled, d.Threads = false, 0 })
	if got := e.EffectiveThreads(); got != 1 {
		t.Errorf("EffectiveThreads before start = %d, want 1", got)
	}
	opts, err := e.Options(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(opts) == 0 {
		t.Fatal("no options")
	}
	e.mu.Lock()
	running := e.client != nil
	e.mu.Unlock()
	if running {
		t.Error("disabled engine left running after probing its options")
	}
	if got := e.EffectiveThreads(); got != 1 { // fake engine default
		t.Errorf("EffectiveThreads = %d, want 1", got)
	}
	d := e.Def()
	d.Threads = 6
	e.SetDef(d)
	if got := e.EffectiveThreads(); got != 6 {
		t.Errorf("EffectiveThreads = %d, want 6", got)
	}
}

func TestOptionChanges(t *testing.T) {
	known := map[string]uci.Option{
		"Hash":       {Name: "Hash", Type: uci.TypeSpin, Default: "16"},
		"SyzygyPath": {Name: "SyzygyPath", Type: uci.TypeString, Default: ""},
		"MultiPV":    {Name: "MultiPV", Type: uci.TypeSpin, Default: "1"},
	}
	lookup := func(k string) (uci.Option, bool) { o, ok := known[k]; return o, ok }
	tests := []struct {
		name             string
		applied, desired map[string]string
		want             map[string]string
	}{
		{"nothing changed", map[string]string{"MultiPV": "2"}, map[string]string{"MultiPV": "2"}, map[string]string{}},
		{"changed and added", map[string]string{"MultiPV": "2"}, map[string]string{"MultiPV": "3", "Hash": "64"},
			map[string]string{"MultiPV": "3", "Hash": "64"}},
		{"removed goes back to default", map[string]string{"Hash": "64", "SyzygyPath": "/tb"}, map[string]string{},
			map[string]string{"Hash": "16", "SyzygyPath": ""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := optionChanges(tt.applied, tt.desired, lookup); !maps.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// memStore is an in-memory Store.
type memStore struct {
	mu   sync.Mutex
	defs map[string]Def
}

func (m *memStore) Engines(context.Context) ([]Def, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Def
	for _, d := range m.defs {
		out = append(out, d.Clone())
	}
	return out, nil
}

func (m *memStore) SaveEngine(_ context.Context, d Def) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.defs == nil {
		m.defs = map[string]Def{}
	}
	m.defs[d.ID] = d.Clone()
	return nil
}

func TestRegistry(t *testing.T) {
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := []Def{
		{ID: "a", Name: "A", Path: fakeEngine, Enabled: true, ArrowColor: "#111111", LimitType: LimitDepth, LimitValue: 2, MultiPV: 1},
		{ID: "b", Name: "B", Path: fakeEngine, Enabled: false, ArrowColor: "#222222", LimitType: LimitNodes, LimitValue: 1000, MultiPV: 1},
	}
	// Stored settings win, except the path, which comes from the config.
	stored := cfg[0].Clone()
	stored.ArrowColor, stored.Path = "#abcdef", "/old/path"
	st := &memStore{defs: map[string]Def{"a": stored}}

	r, err := NewRegistry(ctx, cfg, st, log)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	a, _ := r.Get("a")
	if d := a.Def(); d.ArrowColor != "#abcdef" || d.Path != fakeEngine {
		t.Errorf("merged a = %+v", d)
	}
	if _, ok := st.defs["b"]; !ok {
		t.Error("defaults for b were not saved")
	}

	upd := a.Def()
	upd.MultiPV, upd.Path, upd.ID = 2, "/evil", "zzz"
	got, err := r.Update(ctx, "a", upd)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "a" || got.Path != fakeEngine || got.MultiPV != 2 || st.defs["a"].MultiPV != 2 {
		t.Errorf("Update = %+v (id and path must not change)", got)
	}
	bad := a.Def()
	bad.MultiPV = 99
	if _, err := r.Update(ctx, "a", bad); err == nil {
		t.Error("Update accepted an invalid def")
	}
	if _, err := r.Update(ctx, "nope", upd); !errors.Is(err, ErrNotFound) {
		t.Errorf("Update(unknown) err = %v", err)
	}

	reset, err := r.Reset(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	if reset.ArrowColor != "#111111" || reset.MultiPV != 1 {
		t.Errorf("Reset = %+v", reset)
	}
}
