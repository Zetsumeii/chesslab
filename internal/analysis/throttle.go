package analysis

import (
	"sort"
	"sync"
	"time"

	"github.com/Zetsumeii/chesslab/internal/uci"
)

// throttle coalesces info lines: it keeps the latest line per multipv and
// emits them at most once per interval.
type throttle struct {
	interval time.Duration
	emit     func([]uci.Info)

	mu      sync.Mutex
	pending map[int]uci.Info
	last    time.Time
	timer   *time.Timer
	closed  bool
}

func newThrottle(interval time.Duration, emit func([]uci.Info)) *throttle {
	return &throttle{interval: interval, emit: emit, pending: make(map[int]uci.Info)}
}

func (t *throttle) add(info uci.Info) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	t.pending[info.MultiPV] = info
	if t.timer != nil {
		return // a flush is already scheduled
	}
	wait := t.interval - time.Since(t.last)
	if wait <= 0 {
		t.flushLocked()
		return
	}
	t.timer = time.AfterFunc(wait, func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.timer = nil
		if !t.closed {
			t.flushLocked()
		}
	})
}

// flushLocked emits pending lines sorted by multipv. Emitting under the
// lock keeps batches ordered.
func (t *throttle) flushLocked() {
	if len(t.pending) == 0 {
		return
	}
	batch := make([]uci.Info, 0, len(t.pending))
	for _, info := range t.pending {
		batch = append(batch, info)
	}
	sort.Slice(batch, func(i, j int) bool { return batch[i].MultiPV < batch[j].MultiPV })
	clear(t.pending)
	t.last = time.Now()
	t.emit(batch)
}

// close stops the throttle, emitting what's pending if flush is true.
// Nothing is emitted after close returns.
func (t *throttle) close(flush bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.closed = true
	if t.timer != nil {
		t.timer.Stop()
		t.timer = nil
	}
	if flush {
		t.flushLocked()
	}
}
