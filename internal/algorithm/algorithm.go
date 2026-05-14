package algorithm

import (
	"fmt"

	"github.com/nilbot/dicer-go/pkg/dicer"
)

// Run executes the five-phase assignment algorithm and returns the
// new assignment plus churn metrics. It is single-threaded by contract
// and never blocks on I/O.
func Run(in Inputs) (Output, error) {
	// When there are no available resources we can't run the algorithm
	// — mirror upstream: return the previous assignment unchanged.
	if len(in.Resources.Available) == 0 {
		if in.Previous == nil {
			return Output{}, fmt.Errorf("dicer: no available resources and no previous assignment")
		}
		return Output{Next: in.Previous}, nil
	}
	cfg, err := NewConfig(in.Target, in.Config, len(in.Resources.Available), in.Load.GetLoad(dicer.Full))
	if err != nil {
		return Output{}, err
	}
	// Apply uniform reservation.
	totalReserved := cfg.MaxLoadHint * cfg.Reservation.Fraction() * float64(cfg.NumResources)
	adjustedLoad := in.Load.WithAddedUniformLoad(totalReserved)
	cfg.TotalAdjustedLoad = adjustedLoad.GetLoad(dicer.Full)
	cfg.DesiredLoad = calculateDesiredLoadRange(
		cfg.MaxLoadHint,
		cfg.Imbalance.Ratio(),
		cfg.NumResources,
		cfg.TotalAdjustedLoad,
	)

	if in.Previous == nil {
		next, err := generateInitial(in.Target, cfg, in.Resources, in.Generation)
		if err != nil {
			return Output{}, err
		}
		added, removed, moved := computeChurn(nil, next)
		return Output{Next: next, KeysAdded: added, KeysRemoved: removed, KeysMoved: moved}, nil
	}

	if cfg.NumResources == 0 {
		// Upstream behaviour: when there are no available resources,
		// emit the previous assignment unchanged (only the recorded
		// load is refreshed). For our simplified port we just return
		// the previous assignment.
		return Output{Next: in.Previous}, nil
	}

	m := newMutableFromPrevious(in.Previous, cfg, adjustedLoad, in.Generation, in.Resources)

	constraintPhase(cfg, m)
	deallocationPhase(m)
	mergePhase(cfg, m)
	placementPhase(cfg, m)
	splitPhase(cfg, m)

	// After splitting we may have introduced new slices; ensure each
	// has at least one replica (defensive — placement should have done
	// this).
	ensureNonEmpty(cfg, m)

	out := Output{}
	a, err := m.toAssignment()
	if err != nil {
		return Output{}, fmt.Errorf("dicer: algorithm produced invalid assignment: %w", err)
	}
	out.Next = a
	out.KeysAdded, out.KeysRemoved, out.KeysMoved = computeChurn(in.Previous, a)
	return out, nil
}

func ensureNonEmpty(cfg Config, m *mutableAssignment) {
	avail := m.availableResources()
	if len(avail) == 0 {
		return
	}
	for _, s := range m.slices {
		if len(s.replicas) > 0 {
			continue
		}
		// Add the coldest healthy resource.
		r, ok := coldestAvailable(m, s, avail)
		if !ok {
			continue
		}
		m.addReplica(s, r)
	}
}

// computeChurn approximates the upstream KeysAdded/KeysRemoved/KeysMoved
// metrics by counting added/removed (resource, slice) pairs between
// the two assignments at the slice level. "Moves" are replica edges
// present in the new assignment for a slice that overlapped a different
// slice with a different replica set in the previous assignment.
func computeChurn(prev, next *dicer.Assignment) (added, removed, moved int64) {
	if prev == nil {
		// Everything is added.
		for _, e := range next.Entries() {
			added += int64(len(e.Resources))
		}
		return
	}
	old := make(map[edgeKey]bool)
	for _, e := range prev.Entries() {
		for _, r := range e.Resources {
			old[edgeKey{e.Slice.String(), r.Address.URI}] = true
		}
	}
	cur := make(map[edgeKey]bool)
	for _, e := range next.Entries() {
		for _, r := range e.Resources {
			cur[edgeKey{e.Slice.String(), r.Address.URI}] = true
		}
	}
	for k := range cur {
		if !old[k] {
			added++
		}
	}
	for k := range old {
		if !cur[k] {
			removed++
		}
	}
	return
}

type edgeKey struct {
	slice string
	addr  string
}
