package algorithm

import (
	"fmt"

	"github.com/nilbot/dicer-go/pkg/dicer"
)

// Resources is the set of healthy resources visible to the algorithm,
// plus an optional set of unhealthy resources from the previous
// assignment that need to be deallocated.
type Resources struct {
	Available []dicer.Squid // currently healthy
	Unhealthy []dicer.Squid // present in the previous assignment but not in Available
}

// IsHealthy reports whether r is in Available.
func (rs *Resources) IsHealthy(r dicer.Squid) bool {
	for _, a := range rs.Available {
		if a.Equal(r) {
			return true
		}
	}
	return false
}

// LoadMap tracks the most recent per-slice load measurements reported
// by Slicelets. Mirrors upstream LoadMap.scala's interface, with the
// internal binary-tree index replaced by a simple sorted-vector lookup
// since algorithm runs once per generation tick and is not on the
// per-request hot path.
type LoadMap struct {
	// Entries is sorted by Slice.LowInclusive ascending.
	Entries []LoadEntry
}

// LoadEntry is one slice-level load measurement.
type LoadEntry struct {
	Slice dicer.Slice
	Load  float64
}

// GetLoad returns the total load over s. The slice may span multiple
// LoadMap entries; the algorithm sums them. A slice with no measurement
// is treated as zero load.
func (lm *LoadMap) GetLoad(s dicer.Slice) float64 {
	var sum float64
	for _, e := range lm.Entries {
		if isect, ok := e.Slice.Intersect(s); ok {
			// Approximate per-key load as uniform across e.Slice.
			fraction := keyspaceFraction(isect) / keyspaceFraction(e.Slice)
			sum += e.Load * fraction
		}
	}
	return sum
}

// WithAddedUniformLoad returns a new LoadMap with an additional
// `total` load spread uniformly across the entries by their slice
// keyspace fraction. Used to apply the uniform reservation hint.
func (lm *LoadMap) WithAddedUniformLoad(total float64) LoadMap {
	out := LoadMap{Entries: make([]LoadEntry, len(lm.Entries))}
	for i, e := range lm.Entries {
		out.Entries[i] = LoadEntry{
			Slice: e.Slice,
			Load:  e.Load + total*keyspaceFraction(e.Slice),
		}
	}
	return out
}

// keyspaceFraction returns the fraction of the (uniform 8-byte
// fingerprint) key space spanned by s. For non-finite high bounds we
// treat the upper bound as 2^64. The algorithm uses this only as a
// proportional weight so the exact unit is unimportant.
func keyspaceFraction(s dicer.Slice) float64 {
	low := keyAsUint64(s.LowInclusive)
	var high uint64
	if s.HighExclusive.IsFinite() {
		high = keyAsUint64(s.HighExclusive.AsFinite())
	} else {
		high = ^uint64(0)
	}
	if high <= low {
		return 0
	}
	const denom = float64(^uint64(0)) + 1
	return float64(high-low) / denom
}

// keyAsUint64 interprets the first 8 bytes of k as big-endian. Shorter
// keys are zero-padded on the right (upstream behaviour).
func keyAsUint64(k dicer.SliceKey) uint64 {
	b := k.RawBytes()
	var v uint64
	for i := 0; i < 8; i++ {
		v <<= 8
		if i < len(b) {
			v |= uint64(b[i])
		}
	}
	return v
}

// Config is the per-generation algorithm configuration, derived from
// [dicer.TargetConfig] and the current resource count.
type Config struct {
	Target            dicer.Target
	Imbalance         dicer.ImbalanceTolerance
	Reservation       dicer.ReservationHint
	MaxLoadHint       float64
	MinReplicas       int
	MaxReplicas       int
	NumResources      int
	TotalAdjustedLoad float64
	DesiredLoad       DesiredLoadRange
}

// DesiredLoadRange captures the placement targets.
type DesiredLoadRange struct {
	SplitThreshold                 float64
	MinDesiredLoadExistingResource float64
	MinDesiredLoadNewResource      float64
	MaxDesiredLoad                 float64
}

// NewConfig builds a [Config] from a target config and current state.
// numResources must be ≥ 1.
func NewConfig(target dicer.Target, cfg dicer.TargetConfigFields, numResources int, totalAdjustedLoad float64) (Config, error) {
	if numResources <= 0 {
		return Config{}, fmt.Errorf("dicer: numResources must be positive, got %d", numResources)
	}
	tol, err := dicer.ParseImbalanceTolerance(cfg.PrimaryRateMetric.ImbalanceToleranceHint)
	if err != nil {
		return Config{}, err
	}
	res, err := dicer.ParseReservationHint(cfg.PrimaryRateMetric.UniformLoadReservationHint)
	if err != nil {
		return Config{}, err
	}
	minRep, maxRep := 1, 1
	if cfg.KeyReplication != nil {
		minRep = cfg.KeyReplication.MinReplicas
		maxRep = cfg.KeyReplication.MaxReplicas
	}
	if minRep > numResources {
		minRep = numResources
	}
	if maxRep > numResources {
		maxRep = numResources
	}
	desired := calculateDesiredLoadRange(cfg.PrimaryRateMetric.MaxLoadHint, tol.Ratio(), numResources, totalAdjustedLoad)
	return Config{
		Target:            target,
		Imbalance:         tol,
		Reservation:       res,
		MaxLoadHint:       cfg.PrimaryRateMetric.MaxLoadHint,
		MinReplicas:       minRep,
		MaxReplicas:       maxRep,
		NumResources:      numResources,
		TotalAdjustedLoad: totalAdjustedLoad,
		DesiredLoad:       desired,
	}, nil
}

// calculateDesiredLoadRange ports Algorithm.scala#calculateDesiredLoadRange.
// New resources get a tighter min (above the average); existing
// resources may dip below the average by up to the imbalance tolerance.
func calculateDesiredLoadRange(maxLoadHint, imbalanceRatio float64, numResources int, totalAdjustedLoad float64) DesiredLoadRange {
	avg := totalAdjustedLoad / float64(numResources)
	adjustedMax := maxLoadHint
	if avg > adjustedMax {
		adjustedMax = avg
	}
	tolerance := imbalanceRatio * adjustedMax
	if tolerance <= 0 {
		// upstream uses Double.MinPositiveValue as a floor.
		tolerance = 5e-324
	}
	minExisting := avg - tolerance
	if minExisting <= 0 {
		minExisting = 5e-324
	}
	minNew := avg
	if minNew <= 0 {
		minNew = 5e-324
	}
	maxDesired := avg + tolerance
	if maxDesired < minExisting {
		maxDesired = minExisting
	}
	if maxDesired < minNew {
		maxDesired = minNew
	}
	return DesiredLoadRange{
		SplitThreshold:                 tolerance,
		MinDesiredLoadExistingResource: minExisting,
		MinDesiredLoadNewResource:      minNew,
		MaxDesiredLoad:                 maxDesired,
	}
}

// Inputs aggregates everything Run needs.
type Inputs struct {
	Target     dicer.Target
	Config     dicer.TargetConfigFields
	Resources  Resources
	Previous   *dicer.Assignment // may be nil for the first generation
	Load       LoadMap
	Generation dicer.Generation // generation for the new assignment
}

// Output is what Run returns.
type Output struct {
	Next                              *dicer.Assignment
	KeysAdded, KeysRemoved, KeysMoved int64
}
