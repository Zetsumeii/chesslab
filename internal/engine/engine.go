package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"

	"github.com/Zetsumeii/chesslab/internal/uci"
)

// ErrClosed is returned by an engine after Close.
var ErrClosed = errors.New("engine closed")

// Engine is one configured engine backed by a persistent UCI process.
// The process is started on first use (or by Warm) and restarted
// automatically after a crash. Only one search runs at a time: a new
// Analyze call cancels the running one, so the latest request wins.
//
// Settings changes (SetDef) are applied without restarting the process:
// the UCI options that changed are sent before the next search.
type Engine struct {
	log *slog.Logger

	mu        sync.Mutex
	def       Def
	client    *uci.Client
	applied   map[string]string  // options sent to client, by announced name
	announced []uci.Option       // from the last handshake
	cancel    context.CancelFunc // cancels the current or pending search
	closed    bool

	startMu  sync.Mutex // serializes process starts
	searchMu sync.Mutex // held for the duration of a search
}

// New returns an engine for def. The process isn't started yet.
func New(def Def, log *slog.Logger) *Engine {
	return &Engine{def: def.Clone(), log: log.With("engine", def.ID)}
}

// Def returns a copy of the engine's current settings.
func (e *Engine) Def() Def {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.def.Clone()
}

// Announced returns the options announced by the engine, or nil if it
// hasn't been started yet.
func (e *Engine) Announced() []uci.Option {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.announced
}

// EffectiveThreads is the number of threads the engine uses: the
// configured value, else the engine's default, else 1.
func (e *Engine) EffectiveThreads() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.def.Threads > 0 {
		return e.def.Threads
	}
	for _, o := range e.announced {
		if strings.EqualFold(o.Name, "Threads") {
			if n, err := strconv.Atoi(o.Default); err == nil && n > 0 {
				return n
			}
		}
	}
	return 1
}

// Warm starts the process if it isn't running.
func (e *Engine) Warm(ctx context.Context) error {
	_, err := e.ensure(ctx)
	return err
}

// Options returns the engine's announced options, starting the process
// once to learn them if needed. A disabled engine is stopped again.
func (e *Engine) Options(ctx context.Context) ([]uci.Option, error) {
	if o := e.Announced(); o != nil {
		return o, nil
	}
	if _, err := e.ensure(ctx); err != nil {
		return nil, err
	}
	if !e.Def().Enabled {
		e.stopProcess()
	}
	return e.Announced(), nil
}

// SetDef replaces the engine's settings. The running search, if any, is
// cancelled; changed options are applied before the next search.
// Disabling the engine stops its process once the search has stopped.
func (e *Engine) SetDef(d Def) {
	e.mu.Lock()
	e.def = d.Clone()
	if e.cancel != nil {
		e.cancel()
	}
	e.mu.Unlock()
	if !d.Enabled {
		// Wait for the cancelled search to end (stop → bestmove), so the
		// process isn't killed mid-search.
		e.searchMu.Lock()
		e.stopProcess()
		e.searchMu.Unlock()
	}
}

// stopProcess closes the running process, if any. The engine stays usable.
func (e *Engine) stopProcess() {
	e.mu.Lock()
	c := e.client
	e.client, e.applied = nil, nil
	e.mu.Unlock()
	if c != nil {
		c.Close()
	}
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
	c, closed, def := e.client, e.closed, e.def.Clone()
	e.mu.Unlock()
	if closed {
		return nil, ErrClosed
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

	c, err := uci.Start(ctx, uci.Config{Path: def.Path, Log: e.log})
	if err != nil {
		return nil, err
	}
	opts := desiredOptions(def, c, e.log)
	if err := c.SetOptions(ctx, opts); err != nil {
		c.Close()
		return nil, fmt.Errorf("configure: %w", err)
	}
	e.log.Info("engine started", "name", c.Name())

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		c.Close()
		return nil, ErrClosed
	}
	e.client, e.applied, e.announced = c, opts, c.Options()
	return c, nil
}

// desiredOptions maps settings to setoption values, keyed by the names the
// engine announced. Options the engine doesn't have are skipped, and so
// are buttons (they are actions, not settings).
func desiredOptions(d Def, c *uci.Client, log *slog.Logger) map[string]string {
	want := make(map[string]string, len(d.ExtraOptions)+3)
	for k, v := range d.ExtraOptions {
		want[k] = v
	}
	want["MultiPV"] = strconv.Itoa(d.MultiPV)
	if d.Threads > 0 {
		want["Threads"] = strconv.Itoa(d.Threads)
	}
	if d.HashMB > 0 {
		want["Hash"] = strconv.Itoa(d.HashMB)
	}
	out := make(map[string]string, len(want))
	for k, v := range want {
		o, ok := c.Option(k)
		if !ok {
			if k != "MultiPV" || d.MultiPV > 1 {
				log.Warn("engine has no such option, ignoring", "option", k)
			}
			continue
		}
		if o.Type == uci.TypeButton {
			continue
		}
		out[o.Name] = v
	}
	return out
}

// optionChanges returns the setoption commands that turn applied into
// desired. Options no longer wanted go back to the engine's default.
func optionChanges(applied, desired map[string]string, lookup func(string) (uci.Option, bool)) map[string]string {
	out := make(map[string]string)
	for k, v := range desired {
		if old, ok := applied[k]; !ok || old != v {
			out[k] = v
		}
	}
	for k := range applied {
		if _, ok := desired[k]; !ok {
			if o, ok := lookup(k); ok {
				out[k] = o.Default
			}
		}
	}
	return out
}

// Analyze searches fen with the engine's configured limit, calling onInfo
// for each info line, until the limit is reached, ctx is cancelled or a
// newer Analyze or SetDef call preempts it (then the error is
// context.Canceled). If the engine crashed or hung, the error wraps
// uci.ErrExited or uci.ErrHung and the process is restarted on the next
// call.
func (e *Engine) Analyze(ctx context.Context, fen string, onInfo func(uci.Info)) (uci.BestMove, error) {
	return e.AnalyzeLimit(ctx, fen, e.Limit(), onInfo)
}

// Limit is the engine's configured search limit.
func (e *Engine) Limit() uci.Limit {
	d := e.Def()
	return uci.Limit{Kind: string(d.LimitType), Value: d.LimitValue}
}

// AnalyzeLimit is Analyze with an explicit search limit.
func (e *Engine) AnalyzeLimit(ctx context.Context, fen string, limit uci.Limit, onInfo func(uci.Info)) (uci.BestMove, error) {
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
		return uci.BestMove{}, fmt.Errorf("start %s: %w", e.Def().ID, err)
	}
	def := e.Def()
	if err := e.applyChanges(ctx, c, def); err != nil {
		return uci.BestMove{}, err
	}
	bm, err := c.Search(ctx, fen, limit, onInfo)
	if errors.Is(err, uci.ErrExited) || errors.Is(err, uci.ErrHung) {
		e.log.Error("engine failed", "err", err, "fen", fen)
		c.Close()
	}
	return bm, err
}

// applyChanges sends the options that changed since they were last applied.
// The caller holds searchMu, so no search is running.
func (e *Engine) applyChanges(ctx context.Context, c *uci.Client, def Def) error {
	desired := desiredOptions(def, c, e.log)
	e.mu.Lock()
	changes := optionChanges(e.applied, desired, c.Option)
	e.mu.Unlock()
	if len(changes) == 0 {
		return nil
	}
	e.log.Info("applying options", "options", changes)
	if err := c.SetOptions(ctx, changes); err != nil {
		if !errors.Is(err, context.Canceled) {
			c.Close() // restart with a clean state on the next call
		}
		return fmt.Errorf("apply options: %w", err)
	}
	e.mu.Lock()
	if e.client == c {
		e.applied = desired
	}
	e.mu.Unlock()
	return nil
}

// SettingsHash identifies the settings that affect analysis results: the
// engine binary (path, size and modification time, so an upgrade
// invalidates cached results), MultiPV and extra options (e.g. lc0's
// network). Threads and hash size only change speed and are left out.
func (e *Engine) SettingsHash() string {
	d := e.Def()
	var size, mtime int64
	if p, err := exec.LookPath(d.Path); err == nil {
		if fi, err := os.Stat(p); err == nil {
			size, mtime = fi.Size(), fi.ModTime().UnixNano()
		}
	}
	b, _ := json.Marshal(struct {
		Path    string
		Size    int64
		MTime   int64
		MultiPV int
		Extra   map[string]string // marshaled with sorted keys
	}{d.Path, size, mtime, d.MultiPV, d.ExtraOptions})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:12])
}

// Close stops the engine process for good.
func (e *Engine) Close() {
	e.mu.Lock()
	e.closed = true
	if e.cancel != nil {
		e.cancel()
	}
	e.mu.Unlock()
	e.stopProcess()
}
