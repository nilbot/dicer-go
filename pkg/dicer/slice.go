package dicer

import "fmt"

// Slice is the half-open range [LowInclusive, HighExclusive). HighExclusive
// may be a finite [SliceKey] or the [Inf] sentinel. Field names mirror
// the upstream Scala class.
//
// Construct with [NewSlice] or [SliceAtLeast]; the zero value is invalid.
type Slice struct {
	LowInclusive  SliceKey
	HighExclusive HighSliceKey
}

// Full is the slice covering the entire key space.
var Full = Slice{LowInclusive: Empty, HighExclusive: Inf}

// NewSlice constructs a Slice and validates that low < high.
func NewSlice(low SliceKey, high HighSliceKey) (Slice, error) {
	if low.Compare(high) >= 0 {
		return Slice{}, fmt.Errorf("%w: low %s is not less than high %s",
			errInvalid, low, high)
	}
	return Slice{LowInclusive: low, HighExclusive: high}, nil
}

// MustNewSlice is like [NewSlice] but panics on invalid input. Intended
// for tests and static slice literals.
func MustNewSlice(low SliceKey, high HighSliceKey) Slice {
	s, err := NewSlice(low, high)
	if err != nil {
		panic(err)
	}
	return s
}

// SliceAtLeast returns the half-open slice [low, Inf).
func SliceAtLeast(low SliceKey) Slice {
	return Slice{LowInclusive: low, HighExclusive: Inf}
}

// ContainsKey reports whether k is in [LowInclusive, HighExclusive).
func (s Slice) ContainsKey(k SliceKey) bool {
	return s.LowInclusive.Compare(k) <= 0 && k.Compare(s.HighExclusive) < 0
}

// ContainsSlice reports whether o is fully contained in s.
func (s Slice) ContainsSlice(o Slice) bool {
	return s.LowInclusive.Compare(o.LowInclusive) <= 0 &&
		o.HighExclusive.Compare(s.HighExclusive) <= 0
}

// Overlaps reports whether s and o share any keys.
func (s Slice) Overlaps(o Slice) bool {
	return s.LowInclusive.Compare(o.HighExclusive) < 0 &&
		o.LowInclusive.Compare(s.HighExclusive) < 0
}

// Adjoins reports whether s.HighExclusive == o.LowInclusive (or vice-versa),
// i.e. the two slices can be coalesced without gaps or overlap.
func (s Slice) Adjoins(o Slice) bool {
	if s.HighExclusive.IsFinite() && s.HighExclusive.AsFinite().Equal(o.LowInclusive) {
		return true
	}
	if o.HighExclusive.IsFinite() && o.HighExclusive.AsFinite().Equal(s.LowInclusive) {
		return true
	}
	return false
}

// Intersect returns the intersection of s and o, with ok=false when they
// are disjoint.
func (s Slice) Intersect(o Slice) (Slice, bool) {
	lo := s.LowInclusive
	if o.LowInclusive.CompareKey(lo) > 0 {
		lo = o.LowInclusive
	}
	hi := s.HighExclusive
	if o.HighExclusive.Compare(hi) < 0 {
		hi = o.HighExclusive
	}
	if lo.Compare(hi) >= 0 {
		return Slice{}, false
	}
	return Slice{LowInclusive: lo, HighExclusive: hi}, true
}

// Compare orders by LowInclusive, then HighExclusive.
func (s Slice) Compare(o Slice) int {
	if c := s.LowInclusive.CompareKey(o.LowInclusive); c != 0 {
		return c
	}
	return s.HighExclusive.Compare(o.HighExclusive)
}

func (s Slice) String() string {
	return fmt.Sprintf("[%s .. %s)", s.LowInclusive, s.HighExclusive)
}
