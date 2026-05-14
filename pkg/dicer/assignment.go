package dicer

import (
	"fmt"
	"sort"
)

// ConsistencyMode is the upstream AssignmentConsistencyMode enum.
//
// In Strong mode, Dicer guarantees that at most one Slicelet will believe
// it is assigned to a given key at any given moment. Strong mode requires
// a non-loose [Incarnation]. In Affinity mode, multiple Slicelets may
// transiently believe they own a key, but routing is "sticky" through
// pod restarts since only the [ResourceAddress] is compared.
type ConsistencyMode uint8

const (
	// Affinity is the default mode; routing is by address, not pod UID.
	Affinity ConsistencyMode = iota
	// Strong requires exact Squid match. Not allowed in loose incarnations.
	Strong
)

func (m ConsistencyMode) String() string {
	switch m {
	case Affinity:
		return "Affinity"
	case Strong:
		return "Strong"
	}
	return "Unknown"
}

// SliceAssignment binds one [Slice] to its set of replicas. Mirrors the
// upstream SliceAssignment case class without the (deferred) subslice
// annotations and state-transfer plumbing.
type SliceAssignment struct {
	// Slice is the half-open key range.
	Slice Slice
	// Resources is the replica set. Non-empty; order is irrelevant for
	// correctness but kept stable for deterministic logs.
	Resources []Squid
	// Generation is the assignment generation at which this slice
	// assignment was last observed to change. Required to satisfy
	// generation <= containing-assignment.Generation in the same
	// incarnation.
	Generation Generation
	// PrimaryRateLoad is the measured load reported for this slice, in
	// the units of TargetConfig.PrimaryRateMetric. -1 means "unknown".
	PrimaryRateLoad float64
}

// HasResource reports whether r is in the replica set under Affinity
// semantics (address-only comparison).
func (sa *SliceAssignment) HasResource(r Squid, mode ConsistencyMode) bool {
	for _, candidate := range sa.Resources {
		if mode == Strong {
			if candidate.Equal(r) {
				return true
			}
		} else {
			if candidate.Address == r.Address {
				return true
			}
		}
	}
	return false
}

// Assignment is an immutable, gap-free, non-overlapping cover of
// [Empty, Inf) mapping each [Slice] to one or more [Squid] replicas.
//
// Construct with [NewAssignment]; the entries are validated to form a
// proper cover and sorted by Slice.LowInclusive. Assignments are safe
// for concurrent readers without locks — publish updates with
// sync/atomic.Pointer.
type Assignment struct {
	Generation      Generation
	ConsistencyMode ConsistencyMode
	Frozen          bool
	entries         []SliceAssignment
}

// NewAssignment validates the entries form a complete cover and returns
// the assignment. Entries are copied; the caller may mutate the input
// slice after the call.
func NewAssignment(gen Generation, mode ConsistencyMode, frozen bool, entries []SliceAssignment) (*Assignment, error) {
	if gen.IsEmpty() {
		return nil, fmt.Errorf("dicer: assignment must have non-empty generation")
	}
	if mode == Strong && gen.Incarnation.IsLoose() {
		return nil, fmt.Errorf("dicer: Strong mode requires non-loose incarnation, got %s", gen)
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("dicer: assignment must have at least one entry")
	}
	cp := make([]SliceAssignment, len(entries))
	copy(cp, entries)
	sort.Slice(cp, func(i, j int) bool {
		return cp[i].Slice.LowInclusive.Less(cp[j].Slice.LowInclusive)
	})
	if !cp[0].Slice.LowInclusive.Equal(Empty) {
		return nil, fmt.Errorf("dicer: assignment must start at Empty, got %s", cp[0].Slice.LowInclusive)
	}
	for i, e := range cp {
		if len(e.Resources) == 0 {
			return nil, fmt.Errorf("dicer: entry %d (%s) has no resources", i, e.Slice)
		}
		if e.Generation.Incarnation != gen.Incarnation {
			return nil, fmt.Errorf("dicer: entry %d generation incarnation %d != %d",
				i, e.Generation.Incarnation, gen.Incarnation)
		}
		if e.Generation.After(gen) {
			return nil, fmt.Errorf("dicer: entry %d generation %s > assignment generation %s",
				i, e.Generation, gen)
		}
		if i > 0 {
			prev := cp[i-1].Slice.HighExclusive
			if prev.Compare(e.Slice.LowInclusive) != 0 {
				return nil, fmt.Errorf("dicer: gap/overlap between %s and %s",
					cp[i-1].Slice, e.Slice)
			}
		}
	}
	if cp[len(cp)-1].Slice.HighExclusive.IsFinite() {
		return nil, fmt.Errorf("dicer: assignment must end at Inf, got %s",
			cp[len(cp)-1].Slice.HighExclusive)
	}
	return &Assignment{
		Generation:      gen,
		ConsistencyMode: mode,
		Frozen:          frozen,
		entries:         cp,
	}, nil
}

// Entries returns the slice assignments in slice order. The returned
// slice aliases internal storage and must not be mutated.
func (a *Assignment) Entries() []SliceAssignment { return a.entries }

// LookUp returns the entry owning k. Runs in O(log n) via binary search.
// Safe for concurrent use because Assignment is immutable.
func (a *Assignment) LookUp(k SliceKey) *SliceAssignment {
	// Find first entry whose HighExclusive > k.
	i := sort.Search(len(a.entries), func(i int) bool {
		return a.entries[i].Slice.HighExclusive.Compare(k) > 0
	})
	if i >= len(a.entries) {
		// Should be unreachable for valid assignments.
		i = len(a.entries) - 1
	}
	return &a.entries[i]
}

// AssignedResources returns the set of all replica Squids present in
// any entry. Order is undefined.
func (a *Assignment) AssignedResources() []Squid {
	seen := make(map[Squid]struct{})
	for i := range a.entries {
		for _, r := range a.entries[i].Resources {
			seen[r] = struct{}{}
		}
	}
	out := make([]Squid, 0, len(seen))
	for r := range seen {
		out = append(out, r)
	}
	return out
}
