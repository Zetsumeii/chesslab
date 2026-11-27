// Package uci drives a chess engine over the Universal Chess Interface.
// One Client wraps one engine process and is reused across searches.
package uci

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	// ErrExited means the engine process is gone (crashed or closed).
	ErrExited = errors.New("engine process exited")
	// ErrHung means the engine stopped answering and was killed.
	ErrHung = errors.New("engine not responding")
)

// Config describes how to start an engine.
type Config struct {
	Path string
	Args []string
	Dir  string
	Log  *slog.Logger

	// HandshakeTimeout bounds "uci" → "uciok". Default 10s.
	HandshakeTimeout time.Duration
	// ReadyTimeout bounds "isready" → "readyok". lc0 loads its network on
	// the first isready, so the default is generous: 60s.
	ReadyTimeout time.Duration
	// StopTimeout bounds "stop" → "bestmove". Default 5s.
	StopTimeout time.Duration
}

// Limit is a search limit for "go".
type Limit struct {
	Kind  string // "depth", "movetime", "nodes" or "infinite"
	Value int
}

func (l Limit) goCommand() (string, error) {
	switch l.Kind {
	case "depth", "movetime", "nodes":
		if l.Value <= 0 {
			return "", fmt.Errorf("invalid %s limit %d", l.Kind, l.Value)
		}
		return "go " + l.Kind + " " + strconv.Itoa(l.Value), nil
	case "infinite":
		return "go infinite", nil
	}
	return "", fmt.Errorf("unknown limit kind %q", l.Kind)
}

// Client is a running engine. Its methods are safe for concurrent use;
// operations are serialized, so a search blocks other operations until it
// ends or its context is cancelled.
type Client struct {
	cfg  Config
	log  *slog.Logger
	cmd  *exec.Cmd
	in   io.WriteCloser
	name string

	options map[string]Option // keyed by lower-case name
	order   []string          // option names in announcement order

	lines  chan string   // stdout lines; closed when stdout ends
	exited chan struct{} // closed when the process has exited

	opMu    sync.Mutex // serializes operations (handshake, sync, search)
	writeMu sync.Mutex

	closeOnce sync.Once
	waitErr   error // set before exited is closed
}

// Start launches the engine, performs the UCI handshake and enables
// UCI_ShowWDL when supported. ctx only bounds startup; the process lives
// until Close.
func Start(ctx context.Context, cfg Config) (*Client, error) {
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	if cfg.HandshakeTimeout == 0 {
		cfg.HandshakeTimeout = 10 * time.Second
	}
	if cfg.ReadyTimeout == 0 {
		cfg.ReadyTimeout = 60 * time.Second
	}
	if cfg.StopTimeout == 0 {
		cfg.StopTimeout = 5 * time.Second
	}
	cmd := exec.Command(cfg.Path, cfg.Args...)
	cmd.Dir = cfg.Dir
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("start %s: %w", cfg.Path, err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("start %s: %w", cfg.Path, err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, fmt.Errorf("start %s: %w", cfg.Path, err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", cfg.Path, err)
	}
	c := &Client{
		cfg:     cfg,
		log:     cfg.Log,
		cmd:     cmd,
		in:      stdin,
		options: make(map[string]Option),
		lines:   make(chan string, 256),
		exited:  make(chan struct{}),
	}
	// cmd.Wait closes the pipes, so it must only run once both readers
	// have hit EOF, or the last lines (e.g. a crash message) are lost.
	var readers sync.WaitGroup
	readers.Add(2)
	go func() { defer readers.Done(); c.readStdout(stdout) }()
	go func() { defer readers.Done(); c.readStderr(stderr) }()
	go func() {
		readers.Wait()
		c.waitErr = cmd.Wait()
		close(c.exited)
	}()

	if err := c.handshake(ctx); err != nil {
		c.Close()
		return nil, err
	}
	if _, ok := c.Option("UCI_ShowWDL"); ok {
		if err := c.SetOptions(ctx, map[string]string{"UCI_ShowWDL": "true"}); err != nil {
			c.Close()
			return nil, err
		}
	}
	return c, nil
}

func (c *Client) readStdout(r io.Reader) {
	defer close(c.lines)
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		c.lines <- sc.Text()
	}
}

func (c *Client) readStderr(r io.Reader) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		c.log.Warn("engine stderr", "line", sc.Text())
	}
}

// Name is the engine's "id name".
func (c *Client) Name() string { return c.name }

// Options returns the options announced by the engine, in order.
func (c *Client) Options() []Option {
	out := make([]Option, 0, len(c.order))
	for _, k := range c.order {
		out = append(out, c.options[k])
	}
	return out
}

// Option looks up an announced option. UCI option names are
// case-insensitive.
func (c *Client) Option(name string) (Option, bool) {
	o, ok := c.options[strings.ToLower(name)]
	return o, ok
}

// Exited is closed when the engine process has exited.
func (c *Client) Exited() <-chan struct{} { return c.exited }

func (c *Client) send(cmd string) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	c.log.Debug("engine <", "cmd", cmd)
	if _, err := io.WriteString(c.in, cmd+"\n"); err != nil {
		return fmt.Errorf("%w: write %q: %v", ErrExited, cmd, err)
	}
	return nil
}

// next returns the next stdout line, or an error when the engine exits,
// the timer fires or ctx is done.
func (c *Client) next(ctx context.Context, timeout <-chan time.Time) (string, error) {
	select {
	case line, ok := <-c.lines:
		if !ok {
			return "", c.exitErr()
		}
		return line, nil
	case <-timeout:
		return "", ErrHung
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (c *Client) exitErr() error {
	<-c.exited
	if c.waitErr != nil {
		return fmt.Errorf("%w: %v", ErrExited, c.waitErr)
	}
	return ErrExited
}

func (c *Client) handshake(ctx context.Context) error {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	if err := c.send("uci"); err != nil {
		return err
	}
	timer := time.NewTimer(c.cfg.HandshakeTimeout)
	defer timer.Stop()
	for {
		line, err := c.next(ctx, timer.C)
		if err != nil {
			return fmt.Errorf("uci handshake: %w", err)
		}
		switch {
		case line == "uciok":
			return c.syncLocked(ctx)
		case strings.HasPrefix(line, "id name "):
			c.name = strings.TrimSpace(strings.TrimPrefix(line, "id name "))
		case strings.HasPrefix(line, "option "):
			if o, ok := ParseOption(line); ok {
				k := strings.ToLower(o.Name)
				if _, dup := c.options[k]; !dup {
					c.order = append(c.order, k)
				}
				c.options[k] = o
			}
		}
	}
}

// syncLocked sends "isready" and discards output until "readyok".
// The caller holds opMu.
func (c *Client) syncLocked(ctx context.Context) error {
	if err := c.send("isready"); err != nil {
		return err
	}
	timer := time.NewTimer(c.cfg.ReadyTimeout)
	defer timer.Stop()
	for {
		line, err := c.next(ctx, timer.C)
		if errors.Is(err, ErrHung) {
			c.kill("no readyok")
		}
		if err != nil {
			return fmt.Errorf("isready: %w", err)
		}
		if line == "readyok" {
			return nil
		}
	}
}

// SetOptions sends "setoption" for each entry, then waits for the engine
// to be ready. Values must not contain newlines.
func (c *Client) SetOptions(ctx context.Context, opts map[string]string) error {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	for name, value := range opts {
		if strings.ContainsAny(name+value, "\r\n") {
			return fmt.Errorf("setoption %q: invalid characters", name)
		}
		cmd := "setoption name " + name
		if o, ok := c.Option(name); !ok || o.Type != TypeButton {
			cmd += " value " + value
		}
		if err := c.send(cmd); err != nil {
			return err
		}
	}
	return c.syncLocked(ctx)
}

// Search analyzes fen until limit is reached or ctx is cancelled, calling
// onInfo for every info line (in the reader's goroutine order, never
// concurrently). When ctx is cancelled it sends "stop", consumes the
// "bestmove" and returns ctx's error along with the best move. If the
// engine doesn't answer "stop" in time, it is killed and ErrHung returned.
func (c *Client) Search(ctx context.Context, fen string, limit Limit, onInfo func(Info)) (BestMove, error) {
	if strings.ContainsAny(fen, "\r\n") || strings.TrimSpace(fen) == "" {
		return BestMove{}, fmt.Errorf("invalid fen %q", fen)
	}
	goCmd, err := limit.goCommand()
	if err != nil {
		return BestMove{}, err
	}

	c.opMu.Lock()
	defer c.opMu.Unlock()
	if err := ctx.Err(); err != nil {
		return BestMove{}, err
	}
	// Flushes anything left over and makes sure the engine is idle.
	if err := c.syncLocked(ctx); err != nil {
		return BestMove{}, err
	}
	if err := c.send("position fen " + fen); err != nil {
		return BestMove{}, err
	}
	if err := c.send(goCmd); err != nil {
		return BestMove{}, err
	}

	done := ctx.Done() // nil for contexts that are never cancelled
	stopped := false
	var stopTimer <-chan time.Time
	for {
		select {
		case line, ok := <-c.lines:
			if !ok {
				return BestMove{}, c.exitErr()
			}
			if bm, ok := ParseBestMove(line); ok {
				if stopped {
					return bm, ctx.Err()
				}
				return bm, nil
			}
			if stopped {
				continue // stale info after stop
			}
			if info, ok := ParseInfo(line); ok && onInfo != nil {
				onInfo(info)
			}
		case <-done:
			done, stopped = nil, true
			if err := c.send("stop"); err != nil {
				return BestMove{}, err
			}
			t := time.NewTimer(c.cfg.StopTimeout)
			defer t.Stop()
			stopTimer = t.C
		case <-stopTimer:
			c.kill("no bestmove after stop")
			return BestMove{}, fmt.Errorf("stop: %w", ErrHung)
		}
	}
}

func (c *Client) kill(reason string) {
	c.log.Error("killing engine", "reason", reason)
	_ = c.cmd.Process.Kill()
}

// Close asks the engine to quit and kills it if it doesn't within a
// second. It is safe to call more than once.
func (c *Client) Close() error {
	c.closeOnce.Do(func() {
		// Keep the stdout reader moving so it can reach EOF.
		go func() {
			for range c.lines {
			}
		}()
		_ = c.send("quit")
		_ = c.in.Close()
		select {
		case <-c.exited:
		case <-time.After(time.Second):
			_ = c.cmd.Process.Kill()
			<-c.exited
		}
	})
	return nil
}
