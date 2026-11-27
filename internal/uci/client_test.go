package uci

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Zetsumeii/chesslab/internal/uci/ucitest"
)

const startFEN = "rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - 0 1"

var fakeEngine string

func TestMain(m *testing.M) { ucitest.Main(m, &fakeEngine) }

func start(t *testing.T, args ...string) *Client {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := Start(ctx, Config{Path: fakeEngine, Args: args, StopTimeout: 500 * time.Millisecond})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestHandshake(t *testing.T) {
	c := start(t)
	if c.Name() != "FakeEngine" {
		t.Errorf("Name() = %q", c.Name())
	}
	if len(c.Options()) != 8 {
		t.Errorf("got %d options, want 8", len(c.Options()))
	}
	o, ok := c.Option("multipv") // case-insensitive
	if !ok || o.Type != TypeSpin || o.Default != "1" || o.Max == nil || *o.Max != 500 {
		t.Errorf("Option(multipv) = %+v, %v", o, ok)
	}
	if o, ok := c.Option("Weights File"); !ok || o.Default != "" {
		t.Errorf("Option(Weights File) = %+v, %v", o, ok)
	}
}

func TestSearchDepth(t *testing.T) {
	c := start(t)
	if err := c.SetOptions(context.Background(), map[string]string{"MultiPV": "2", "Clear Hash": ""}); err != nil {
		t.Fatal(err)
	}
	var infos []Info
	var texts []string
	bm, err := c.Search(context.Background(), startFEN, Limit{Kind: "depth", Value: 3}, func(i Info) {
		if i.Text != "" {
			texts = append(texts, i.Text)
			return
		}
		infos = append(infos, i)
	})
	if err != nil {
		t.Fatal(err)
	}
	if bm != (BestMove{Move: "e2e4", Ponder: "e7e5"}) {
		t.Errorf("bestmove = %+v", bm)
	}
	if len(texts) != 1 || texts[0] != "position set" {
		t.Errorf("info strings = %q", texts)
	}
	if len(infos) != 6 { // 3 depths × 2 lines
		t.Fatalf("got %d infos, want 6", len(infos))
	}
	last := infos[len(infos)-1]
	if last.Depth != 3 || last.MultiPV != 2 || !last.HasScore || last.WDL == nil || len(last.PV) != 3 {
		t.Errorf("last info = %+v (WDL should be enabled by Start)", last)
	}
}

func TestSearchCancelThenSearchAgain(t *testing.T) {
	c := start(t)
	for i := range 3 {
		ctx, cancel := context.WithCancel(context.Background())
		got := make(chan struct{}, 1)
		go func() {
			<-got
			cancel()
		}()
		bm, err := c.Search(ctx, startFEN, Limit{Kind: "infinite"}, func(Info) {
			select {
			case got <- struct{}{}:
			default:
			}
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("round %d: err = %v, want context.Canceled", i, err)
		}
		if bm.Move != "e2e4" {
			t.Errorf("round %d: bestmove after stop = %+v", i, bm)
		}
	}
	// The fake engine exits on protocol violations (e.g. "position" during
	// a search), so a working final search proves stop was honored.
	if _, err := c.Search(context.Background(), startFEN, Limit{Kind: "depth", Value: 1}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentSearchesAreSerialized(t *testing.T) {
	c := start(t)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Go(func() {
			_, err := c.Search(context.Background(), startFEN, Limit{Kind: "depth", Value: 2}, nil)
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
}

func TestCrash(t *testing.T) {
	c := start(t)
	_, err := c.Search(context.Background(), ucitest.CrashFEN, Limit{Kind: "depth", Value: 1}, nil)
	if !errors.Is(err, ErrExited) {
		t.Fatalf("err = %v, want ErrExited", err)
	}
	select {
	case <-c.Exited():
	case <-time.After(time.Second):
		t.Fatal("Exited() not closed")
	}
	if _, err := c.Search(context.Background(), startFEN, Limit{Kind: "depth", Value: 1}, nil); !errors.Is(err, ErrExited) {
		t.Fatalf("search after crash: err = %v, want ErrExited", err)
	}
}

func TestHungOnStop(t *testing.T) {
	c := start(t, "-ignore-stop")
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	begin := time.Now()
	_, err := c.Search(ctx, startFEN, Limit{Kind: "infinite"}, nil)
	if !errors.Is(err, ErrHung) {
		t.Fatalf("err = %v, want ErrHung", err)
	}
	if d := time.Since(begin); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
	select {
	case <-c.Exited():
	case <-time.After(time.Second):
		t.Fatal("hung engine was not killed")
	}
}

func TestSlowHandshakeTimesOut(t *testing.T) {
	_, err := Start(context.Background(), Config{
		Path:             fakeEngine,
		Args:             []string{"-uciok-delay", "2s"},
		HandshakeTimeout: 100 * time.Millisecond,
	})
	if !errors.Is(err, ErrHung) {
		t.Fatalf("err = %v, want ErrHung", err)
	}
}

func TestSlowHandshakeWithinTimeout(t *testing.T) {
	start(t, "-uciok-delay", "100ms")
}

func TestStartMissingBinary(t *testing.T) {
	if _, err := Start(context.Background(), Config{Path: "/nonexistent/engine"}); err == nil {
		t.Fatal("expected an error")
	}
}

func TestSearchRejectsBadInput(t *testing.T) {
	c := start(t)
	tests := []struct {
		name  string
		fen   string
		limit Limit
	}{
		{"newline injection", startFEN + "\nquit", Limit{Kind: "depth", Value: 1}},
		{"empty fen", " ", Limit{Kind: "depth", Value: 1}},
		{"bad limit kind", startFEN, Limit{Kind: "mate", Value: 1}},
		{"zero depth", startFEN, Limit{Kind: "depth"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := c.Search(context.Background(), tt.fen, tt.limit, nil); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
	if err := c.SetOptions(context.Background(), map[string]string{"Hash": "1\nquit"}); err == nil {
		t.Fatal("SetOptions accepted a newline")
	}
}

func TestCloseIsIdempotent(t *testing.T) {
	c := start(t)
	c.Close()
	c.Close()
	select {
	case <-c.Exited():
	default:
		t.Fatal("process still running after Close")
	}
}
