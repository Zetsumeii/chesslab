package engine

import (
	"context"
	"errors"
	"io"
	"log/slog"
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
