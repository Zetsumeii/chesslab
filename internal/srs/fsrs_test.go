package srs

import (
	"math"
	"testing"
	"time"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-4 }

func TestFirstReview(t *testing.T) {
	s := New()
	now := time.Unix(1_800_000_000, 0)
	tests := []struct {
		r        Rating
		wantS    float64
		wantD    float64
		wantDays int
	}{
		// S0 = w[G-1]; D0 = w4 - e^(w5·(G-1)) + 1, clamped to [1, 10].
		{Again, 0.212, 6.4133, 1},
		{Good, 2.3065, 6.4133 - math.Exp(0.8334*2) + 1, 2},
		{Easy, 8.2956, 1, 8},
	}
	for _, tt := range tests {
		m, days := s.Review(nil, time.Time{}, now, tt.r)
		if !near(m.Stability, tt.wantS) || !near(m.Difficulty, tt.wantD) || days != tt.wantDays {
			t.Errorf("rating %d: %+v, %d days; want S=%v D=%v %d days", tt.r, m, days, tt.wantS, tt.wantD, tt.wantDays)
		}
	}
}

func TestRetrievabilityAtStability(t *testing.T) {
	// By definition, recall probability is 90% after `stability` days, so
	// with 90% desired retention the interval equals the stability.
	s := New()
	for _, st := range []float64{0.5, 3, 40} {
		if r := s.Retrievability(st, st); !near(r, 0.9) {
			t.Errorf("R(S=%v) = %v, want 0.9", st, r)
		}
		if days := s.IntervalDays(st); days != max(int(math.Round(st)), 1) {
			t.Errorf("interval(S=%v) = %d", st, days)
		}
	}
	if s.IntervalDays(1e9) != s.MaxIntervalDays {
		t.Error("interval not capped")
	}
}

func TestReviewsOverTime(t *testing.T) {
	s := New()
	now := time.Unix(1_800_000_000, 0)
	m, days := s.Review(nil, time.Time{}, now, Good)

	// Successful reviews on the due date: intervals keep growing.
	prevDays := days
	for i := 0; i < 5; i++ {
		last := now
		now = now.Add(time.Duration(days) * 24 * time.Hour)
		next, nd := s.Review(&m, last, now, Good)
		if nd <= prevDays || next.Stability <= m.Stability {
			t.Fatalf("review %d: interval %d after %d, S %v after %v", i, nd, prevDays, next.Stability, m.Stability)
		}
		m, days, prevDays = next, nd, nd
	}

	// A lapse: stability drops (capped below the old one), difficulty rises.
	last := now
	now = now.Add(time.Duration(days) * 24 * time.Hour)
	lapsed, ld := s.Review(&m, last, now, Again)
	if lapsed.Stability >= m.Stability || lapsed.Difficulty <= m.Difficulty || ld >= days {
		t.Errorf("lapse: %+v (%d days) from %+v (%d days)", lapsed, ld, m, days)
	}
	if cap := m.Stability / math.Exp(s.W[17]*s.W[18]); lapsed.Stability > cap+1e-9 {
		t.Errorf("post-lapse stability %v above cap %v", lapsed.Stability, cap)
	}
}

func TestSameDayReview(t *testing.T) {
	s := New()
	now := time.Unix(1_800_000_000, 0)
	m, _ := s.Review(nil, time.Time{}, now, Good)
	later := now.Add(2 * time.Hour)
	good, _ := s.Review(&m, now, later, Good)
	again, _ := s.Review(&m, now, later, Again)
	// Short-term formula: Good never lowers stability, Again does.
	if good.Stability < m.Stability || again.Stability >= m.Stability {
		t.Errorf("same day: good %v, again %v, before %v", good.Stability, again.Stability, m.Stability)
	}
	want := m.Stability * math.Max(math.Exp(s.W[17]*(0+s.W[18]))*math.Pow(m.Stability, -s.W[19]), 1)
	if !near(good.Stability, want) {
		t.Errorf("same-day Good stability = %v, want %v", good.Stability, want)
	}
}

func TestDifficultyStaysInRange(t *testing.T) {
	s := New()
	m := Memory{Stability: 5, Difficulty: 9.9}
	t0 := time.Unix(1_800_000_000, 0)
	for i := 0; i < 20; i++ {
		t1 := t0.Add(48 * time.Hour)
		m, _ = s.Review(&m, t0, t1, Again)
		t0 = t1
		if m.Difficulty < 1 || m.Difficulty > 10 || m.Stability < minStability {
			t.Fatalf("out of range: %+v", m)
		}
	}
	for i := 0; i < 20; i++ {
		t1 := t0.Add(48 * time.Hour)
		m, _ = s.Review(&m, t0, t1, Easy)
		t0 = t1
		if m.Difficulty < 1 || m.Difficulty > 10 {
			t.Fatalf("out of range: %+v", m)
		}
	}
}
