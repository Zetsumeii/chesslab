// Package srs schedules repertoire reviews with FSRS-6 (Free Spaced
// Repetition Scheduler), following the reference implementation
// open-spaced-repetition/py-fsrs (fsrs/scheduler.py) with its default
// parameters. Learning steps and interval fuzzing are left out: every
// review schedules the next one directly from the memory state.
package srs

import (
	"math"
	"time"
)

// Rating is the grade of a review.
type Rating int

const (
	Again Rating = 1
	Hard  Rating = 2
	Good  Rating = 3
	Easy  Rating = 4
)

// DefaultParams are FSRS-6's default parameters w0..w20 (py-fsrs).
var DefaultParams = [21]float64{
	0.212, 1.2931, 2.3065, 8.2956, 6.4133, 0.8334, 3.0194, 0.001, 1.8722, 0.1666,
	0.796, 1.4835, 0.0614, 0.2629, 1.6483, 0.6014, 1.8729, 0.5425, 0.0912, 0.0658,
	0.1542,
}

const (
	minDifficulty = 1.0
	maxDifficulty = 10.0
	minStability  = 0.001
)

// Memory is the FSRS memory state of an item.
type Memory struct {
	Stability  float64 // days until retrievability drops to 90%
	Difficulty float64 // 1 (easy) to 10 (hard)
}

// Scheduler computes memory states and intervals.
type Scheduler struct {
	W                [21]float64
	DesiredRetention float64 // probability of recall at the due date
	MaxIntervalDays  int
}

// New returns a scheduler with the default parameters and 90% retention.
func New() Scheduler {
	return Scheduler{W: DefaultParams, DesiredRetention: 0.9, MaxIntervalDays: 36500}
}

func (s Scheduler) decay() float64  { return -s.W[20] }
func (s Scheduler) factor() float64 { return math.Pow(0.9, 1/s.decay()) - 1 }

// Retrievability is the probability of recall after elapsedDays.
func (s Scheduler) Retrievability(elapsedDays, stability float64) float64 {
	return math.Pow(1+s.factor()*elapsedDays/stability, s.decay())
}

func clampDifficulty(d float64) float64 {
	return math.Min(math.Max(d, minDifficulty), maxDifficulty)
}

func (s Scheduler) initialStability(r Rating) float64 {
	return math.Max(s.W[r-1], minStability)
}

func (s Scheduler) initialDifficulty(r Rating) float64 {
	return s.W[4] - math.Exp(s.W[5]*float64(r-1)) + 1
}

// nextDifficulty applies linear damping, then mean reversion toward the
// initial difficulty of an Easy rating.
func (s Scheduler) nextDifficulty(d float64, r Rating) float64 {
	delta := -s.W[6] * float64(r-3)
	damped := d + (10-d)*delta/9
	return clampDifficulty(s.W[7]*s.initialDifficulty(Easy) + (1-s.W[7])*damped)
}

func (s Scheduler) recallStability(d, st, ret float64, r Rating) float64 {
	hardPenalty, easyBonus := 1.0, 1.0
	if r == Hard {
		hardPenalty = s.W[15]
	}
	if r == Easy {
		easyBonus = s.W[16]
	}
	return st * (1 + math.Exp(s.W[8])*(11-d)*math.Pow(st, -s.W[9])*
		(math.Exp((1-ret)*s.W[10])-1)*hardPenalty*easyBonus)
}

func (s Scheduler) forgetStability(d, st, ret float64) float64 {
	long := s.W[11] * math.Pow(d, -s.W[12]) * (math.Pow(st+1, s.W[13]) - 1) * math.Exp((1-ret)*s.W[14])
	return math.Min(long, st/math.Exp(s.W[17]*s.W[18]))
}

// shortTermStability is used for reviews on the same day.
func (s Scheduler) shortTermStability(st float64, r Rating) float64 {
	inc := math.Exp(s.W[17]*(float64(r)-3+s.W[18])) * math.Pow(st, -s.W[19])
	if r >= Hard {
		inc = math.Max(inc, 1)
	}
	return math.Max(st*inc, minStability)
}

// IntervalDays is the number of days until recall probability falls to
// the desired retention (rounded, at least 1).
func (s Scheduler) IntervalDays(stability float64) int {
	days := stability / s.factor() * (math.Pow(s.DesiredRetention, 1/s.decay()) - 1)
	return min(max(int(math.Round(days)), 1), s.MaxIntervalDays)
}

// Review returns the memory state after a review graded r at now, and the
// next interval in days. prev is nil for an item never reviewed (or
// reviewed before scheduling existed); last is the previous review time.
func (s Scheduler) Review(prev *Memory, last, now time.Time, r Rating) (Memory, int) {
	var m Memory
	if prev == nil || prev.Stability <= 0 {
		m = Memory{Stability: s.initialStability(r), Difficulty: clampDifficulty(s.initialDifficulty(r))}
	} else {
		elapsed := math.Floor(now.Sub(last).Hours() / 24)
		switch {
		case elapsed < 1:
			m.Stability = s.shortTermStability(prev.Stability, r)
		case r == Again:
			m.Stability = s.forgetStability(prev.Difficulty, prev.Stability, s.Retrievability(elapsed, prev.Stability))
		default:
			m.Stability = s.recallStability(prev.Difficulty, prev.Stability, s.Retrievability(elapsed, prev.Stability), r)
		}
		m.Stability = math.Max(m.Stability, minStability)
		m.Difficulty = s.nextDifficulty(prev.Difficulty, r)
	}
	return m, s.IntervalDays(m.Stability)
}
