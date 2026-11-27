// Command fakeengine is a minimal UCI engine used by tests. It never
// plays chess: it emits synthetic info lines and a fixed best move.
//
// Special behaviors:
//   - "go" on CrashFEN makes the process exit with status 3.
//   - -uciok-delay delays the handshake (slow engine).
//   - -ignore-stop makes "stop" a no-op, so "go infinite" never ends (hung engine).
//   - Receiving "position" or "setoption" while searching is a protocol
//     violation: the engine prints it to stderr and exits with status 2.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// CrashFEN is the position on which "go" crashes the engine.
const CrashFEN = "8/8/8/8/8/8/8/8 w - - 0 1"

var (
	name         = flag.String("name", "FakeEngine", "engine name reported by `id name`")
	uciokDelay   = flag.Duration("uciok-delay", 0, "delay before answering uciok")
	ignoreStop   = flag.Bool("ignore-stop", false, "ignore the stop command")
	infoInterval = flag.Duration("info-interval", 5*time.Millisecond, "delay between depths")
)

type engine struct {
	out     *bufio.Writer
	outMu   sync.Mutex
	fen     string
	multiPV int
	wdl     bool
	verbose bool

	searching bool
	stop      chan struct{}
	done      chan struct{}
}

func main() {
	flag.Parse()
	e := &engine{out: bufio.NewWriter(os.Stdout), multiPV: 1, fen: "startpos"}
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		line := strings.TrimSpace(in.Text())
		cmd, rest, _ := strings.Cut(line, " ")
		e.reap()
		switch cmd {
		case "uci":
			time.Sleep(*uciokDelay)
			e.send("id name " + *name)
			e.send("id author Chess Lab tests")
			e.send("option name Threads type spin default 1 min 1 max 512")
			e.send("option name Hash type spin default 16 min 1 max 33554432")
			e.send("option name MultiPV type spin default 1 min 1 max 500")
			e.send("option name UCI_ShowWDL type check default false")
			e.send("option name Clear Hash type button")
			e.send("option name Weights File type string default <empty>")
			e.send("option name Backend type combo default eigen var eigen var cuda")
			e.send("option name VerboseMoveStats type check default false")
			e.send("uciok")
		case "isready":
			e.send("readyok")
		case "setoption":
			e.violationIfSearching(line)
			e.setOption(rest)
		case "ucinewgame":
		case "position":
			e.violationIfSearching(line)
			if fen, ok := strings.CutPrefix(rest, "fen "); ok {
				e.fen = fen
			} else {
				e.fen = rest
			}
			e.send("info string position set")
		case "go":
			if e.searching {
				violation("go while searching")
			}
			if e.fen == CrashFEN {
				fmt.Fprintln(os.Stderr, "fakeengine: crashing as requested")
				os.Exit(3)
			}
			e.startSearch(strings.Fields(rest))
		case "stop":
			if e.searching && !*ignoreStop {
				close(e.stop)
				<-e.done
				e.searching = false
			}
		case "quit":
			return
		default:
			e.send("info string unknown command: " + line)
		}
	}
}

func violation(what string) {
	fmt.Fprintln(os.Stderr, "fakeengine: PROTOCOL VIOLATION:", what)
	os.Exit(2)
}

func (e *engine) violationIfSearching(line string) {
	if e.searching {
		violation(line + " while searching")
	}
}

// reap notices searches that finished on their own.
func (e *engine) reap() {
	if !e.searching {
		return
	}
	select {
	case <-e.done:
		e.searching = false
	default:
	}
}

func (e *engine) send(s string) {
	e.outMu.Lock()
	defer e.outMu.Unlock()
	e.out.WriteString(s)
	e.out.WriteByte('\n')
	e.out.Flush()
}

func (e *engine) setOption(rest string) {
	// "name <id> [value <x>]"
	rest = strings.TrimPrefix(rest, "name ")
	name, value, _ := strings.Cut(rest, " value ")
	switch strings.ToLower(name) {
	case "multipv":
		if n, err := strconv.Atoi(value); err == nil && n > 0 {
			e.multiPV = n
		}
	case "uci_showwdl":
		e.wdl = value == "true"
	case "verbosemovestats":
		e.verbose = value == "true"
	}
}

func (e *engine) startSearch(args []string) {
	maxDepth := 0 // 0 = until stopped
	var deadline time.Time
	for i := 0; i+1 < len(args); i++ {
		n, err := strconv.Atoi(args[i+1])
		if err != nil {
			continue
		}
		switch args[i] {
		case "depth":
			maxDepth = n
		case "nodes":
			maxDepth = max(1, n/1000)
		case "movetime":
			deadline = time.Now().Add(time.Duration(n) * time.Millisecond)
		}
	}
	e.searching = true
	e.stop = make(chan struct{})
	e.done = make(chan struct{})
	go e.search(maxDepth, deadline, e.multiPV, e.wdl, e.verbose, e.stop, e.done)
}

// search emits info lines until a limit is hit or stop is closed. done is
// closed before "bestmove" is printed, so a client reacting to bestmove
// never races with the end of the search.
func (e *engine) search(maxDepth int, deadline time.Time, multiPV int, wdl, verbose bool, stop, done chan struct{}) {
	defer func() {
		close(done)
		if verbose {
			// Like lc0's VerboseMoveStats, printed right before bestmove.
			for _, m := range []struct {
				uci string
				p   string
			}{{"g1f3", "20.00"}, {"d2d4", "30.00"}, {"e2e4", "45.50"}, {"e1h1", " 4.50"}} {
				e.send(fmt.Sprintf("info string %-5s (322 ) N:       0 (+ 0) (P: %s%%) (WL:  -.-----) (D: -.---) (M:  -.-) (Q: -0.01451) (U: 0.42345) (S:  0.43800) (V:  -.----) ", m.uci, m.p))
			}
			e.send("info string node  ( 20) N:       1 (+ 0) (P: 100.0%) (WL:  -.-----) (D: -.---) (M:  -.-) (Q:  0.00000) (V:  0.0123) ")
		}
		e.send("bestmove e2e4 ponder e7e5")
	}()
	start := time.Now()
	for depth := 1; ; depth++ {
		for k := 1; k <= multiPV; k++ {
			line := fmt.Sprintf("info depth %d seldepth %d multipv %d score cp %d", depth, depth+2, k, 30-10*(k-1))
			if wdl {
				line += " wdl 500 300 200"
			}
			line += fmt.Sprintf(" nodes %d nps 1000000 hashfull 1 tbhits 0 time %d pv e2e4 e7e5 g1f3",
				depth*1000, time.Since(start).Milliseconds())
			e.send(line)
		}
		if maxDepth > 0 && depth >= maxDepth {
			break
		}
		if !deadline.IsZero() && time.Now().After(deadline) {
			break
		}
		select {
		case <-stop:
			return
		case <-time.After(*infoInterval):
		}
	}
}
