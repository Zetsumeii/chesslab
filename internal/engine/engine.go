package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"

	"github.com/Zetsumeii/chesslab/internal/uci"
)

// Engine is one configured engine backed by a persistent UCI process.
// The process is started on first use (or by Warm) and restarted
// automatically after a crash. Only one search runs at a time: a new
// Analyze call cancels the running one, so the latest request wins.
type Engine struct {
	def  Def
	log  *slog.Logger
	opts uci.Config // template for starting the process

	mu      sync.Mutex
	client  *uci.Client
	cancel  context.CancelFunc // cancels the current or pending search
	closed  bool
	startMu sync.Mutex // serializes process starts

	searchMu sync.Mutex // held for the duration of a search
}

// New returns an engine for def. The process isn't started yet.
func New(def Def, log *slog.Logger) *Engine {
	log = log.With("engine", def.ID)
	return &Engine{
		def:  def,
		log:  log,
		opts: uci.Config{Path: def.Path, Log: log},
	}
}

// Def returns the engine's definition.
func (e *Engine) Def() Def { return e.def }

// Warm starts the process if it isn't running.
func (e *Engine) Warm(ctx context.Context) error {
	_, err := e.ensure(ctx)
	return err
}

// ensure returns a running client, starting one if needed. Startup is
// bounded by the UCI timeouts but not cancelled with ctx: lc0 can take
// seconds to load its network, and fast navigation must not keep killing
// it halfway.
func (e *Engine) ensure(ctx context.Context) (*uci.Client, error) {
	ctx = context.WithoutCancel(ctx)
	e.startMu.Lock()
	defer e.startMu.Unlock()

	e.mu.Lock()
	c, closed := e.client, e.closed
	e.mu.Unlock()
	if closed {
		return nil, errors.New("engine closed")
	}
	if c != nil {
		select {
		case <-c.Exited():
			e.log.Warn("engine process exited, restarting")
			c.Close()
		default:
			return c, nil
		}
	}

	c, err := uci.Start(ctx, e.opts)
	if err != nil {
		return nil, err
	}
	if err := c.SetOptions(ctx, e.uciOptions(c)); err != nil {
		c.Close()
		return nil, fmt.Errorf("configure: %w", err)
	}
	e.log.Info("engine started", "name", c.Name())

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		c.Close()
		return nil, errors.New("engine closed")
	}
	e.client = c
	return c, nil
}

// uciOptions maps the definition to setoption values, keeping only the
// options the engine announced.
func (e *Engine) uciOptions(c *uci.Client) map[string]string {
	want := make(map[string]string, len(e.def.ExtraOptions)+3)
	for k, v := range e.def.ExtraOptions {
		want[k] = v
	}
	want["MultiPV"] = strconv.Itoa(e.def.MultiPV)
	if e.def.Threads > 0 {
		want["Threads"] = strconv.Itoa(e.def.Threads)
	}
	if e.def.HashMB > 0 {
		want["Hash"] = strconv.Itoa(e.def.HashMB)
	}
	out := make(map[string]string, len(want))
	for k, v := range want {
		o, ok := c.Option(k)
		if !ok {
			if k != "MultiPV" || e.def.MultiPV > 1 {
				e.log.Warn("engine has no such option, ignoring", "option", k)
			}
			continue
		}
		out[o.Name] = v
	}
	return out
}

// Analyze searches fen with the engine's configured limit, calling onInfo
// for each info line, until the limit is reached, ctx is cancelled or a
// newer Analyze call preempts it (then the error is context.Canceled).
// If the engine crashed or hung, the error wraps uci.ErrExited or
// uci.ErrHung and the process is restarted on the next call.
func (e *Engine) Analyze(ctx context.Context, fen string, onInfo func(uci.Info)) (uci.BestMove, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	e.mu.Lock()
	if e.cancel != nil {
		e.cancel() // preempt the running or pending search
	}
	e.cancel = cancel
	e.mu.Unlock()

	e.searchMu.Lock()
	defer e.searchMu.Unlock()
	if err := ctx.Err(); err != nil {
		return uci.BestMove{}, err // preempted while waiting
	}

	c, err := e.ensure(ctx)
	if err != nil {
		return uci.BestMove{}, fmt.Errorf("start %s: %w", e.def.ID, err)
	}
	limit := uci.Limit{Kind: string(e.def.LimitType), Value: e.def.LimitValue}
	bm, err := c.Search(ctx, fen, limit, onInfo)
	if errors.Is(err, uci.ErrExited) || errors.Is(err, uci.ErrHung) {
		e.log.Error("engine failed", "err", err, "fen", fen)
		c.Close()
	}
	return bm, err
}

// Close stops the engine process.
func (e *Engine) Close() {
	e.mu.Lock()
	e.closed = true
	c := e.client
	e.client = nil
	if e.cancel != nil {
		e.cancel()
	}
	e.mu.Unlock()
	if c != nil {
		c.Close()
	}
}
