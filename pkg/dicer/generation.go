package dicer

import (
	"fmt"
	"time"
)

// Incarnation is the upper-64 bits of the 128-bit logical [Generation].
// Even values are "non-loose" (durable stores with linear history);
// odd values are "loose" (in-memory / non-durable). The zero value is
// the minimum [Incarnation] and is loose.
//
// See upstream Generation.scala for the discussion of why this matters
// for the diff protocol.
type Incarnation uint64

// MinIncarnation is the smallest legal [Incarnation]; it is loose.
const MinIncarnation Incarnation = 0

// upperBoundFatFingerGuardrail mirrors the upstream guardrail that
// prevents the incarnation space from being exhausted by accident.
const upperBoundFatFingerGuardrail Incarnation = 5 << 48

// NewIncarnation validates and returns an Incarnation.
func NewIncarnation(value uint64) (Incarnation, error) {
	v := Incarnation(value)
	if v >= upperBoundFatFingerGuardrail {
		return 0, fmt.Errorf("dicer: incarnation %d exceeds guardrail (5<<48)", value)
	}
	return v, nil
}

// IsNonLoose reports whether this incarnation represents a durable store
// with linear-history guarantees.
func (i Incarnation) IsNonLoose() bool { return i != 0 && i%2 == 0 }

// IsLoose is the negation of [Incarnation.IsNonLoose].
func (i Incarnation) IsLoose() bool { return !i.IsNonLoose() }

// NextLoose returns the next loose incarnation strictly greater than i.
func (i Incarnation) NextLoose() Incarnation { return i.next(true) }

// NextNonLoose returns the next non-loose incarnation strictly greater than i.
func (i Incarnation) NextNonLoose() Incarnation { return i.next(false) }

func (i Incarnation) next(loose bool) Incarnation {
	n := i + 1
	for n.IsLoose() != loose {
		n++
	}
	return n
}

// Generation versions an assignment. The lexicographic ordering of
// (Incarnation, Number) is the linear history of the assignment.
//
// Number tracks milliseconds since the Unix epoch in durable stores,
// constrained only to be strictly monotonic per (target, incarnation).
type Generation struct {
	Incarnation Incarnation
	Number      uint64
}

// EmptyGeneration is the sentinel "no knowledge" value. Not a valid
// generation for a real assignment; sorts before every other generation.
var EmptyGeneration = Generation{}

// Compare returns -1, 0, +1 ordering g and other lexicographically.
func (g Generation) Compare(other Generation) int {
	switch {
	case g.Incarnation < other.Incarnation:
		return -1
	case g.Incarnation > other.Incarnation:
		return 1
	case g.Number < other.Number:
		return -1
	case g.Number > other.Number:
		return 1
	default:
		return 0
	}
}

// After reports whether g is strictly newer than other.
func (g Generation) After(other Generation) bool { return g.Compare(other) > 0 }

// Equal reports bitwise equality.
func (g Generation) Equal(other Generation) bool { return g == other }

// IsEmpty reports whether g is [EmptyGeneration].
func (g Generation) IsEmpty() bool { return g == EmptyGeneration }

func (g Generation) String() string {
	return fmt.Sprintf("%d#%d", g.Incarnation, g.Number)
}

// NextGenerationForTime returns a generation in `incarnation` strictly
// greater than lowerBoundExclusive. The generation number tracks
// `now.UnixMilli()` when possible; if that would not satisfy the
// strict-monotonicity constraint, the next-greater value is used.
//
// Mirrors upstream Generation.createForCurrentTime.
func NextGenerationForTime(incarnation Incarnation, now time.Time, lowerBoundExclusive Generation) Generation {
	if lowerBoundExclusive.Incarnation > incarnation {
		panic(fmt.Sprintf("dicer: store incarnation regression %d > %d",
			lowerBoundExclusive.Incarnation, incarnation))
	}
	nowMs := uint64(now.UnixMilli())
	candidate := Generation{Incarnation: incarnation, Number: nowMs}
	if candidate.After(lowerBoundExclusive) {
		return candidate
	}
	return Generation{Incarnation: incarnation, Number: lowerBoundExclusive.Number + 1}
}
