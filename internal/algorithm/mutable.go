package algorithm

import (
	"sort"

	"github.com/nilbot/dicer-go/pkg/dicer"
)

// mutableAssignment is the working state for one algorithm run.
// Mirrors upstream MutableAssignment.scala at the data-structure level
// (a doubly-linked list of slice assignments + a map of per-resource
// state) but uses Go slices instead of intrusive heaps where the
// asymptotic difference is negligible at the upstream scale (<10k
// slices per target).
type mutableAssignment struct {
	gen    dicer.Generation
	slices []*mutableSlice // sorted by Slice.LowInclusive
	res    map[dicer.Squid]*resourceState
	load   LoadMap // adjusted load map
	cfg    Config
}

type mutableSlice struct {
	slice           dicer.Slice
	replicas        []dicer.Squid
	prevGen         dicer.Generation // when this assignment last "changed"
	primaryRateLoad float64
}

func (m *mutableSlice) numReplicas() int { return len(m.replicas) }

// load is the algorithm's view of the per-slice load (not per-replica).
func (m *mutableSlice) load(lm *LoadMap) float64 { return lm.GetLoad(m.slice) }

// perReplicaLoad assumes uniform distribution across replicas.
func (m *mutableSlice) perReplicaLoad(lm *LoadMap) float64 {
	n := m.numReplicas()
	if n == 0 {
		return 0
	}
	return m.load(lm) / float64(n)
}

type resourceState struct {
	squid   dicer.Squid
	slices  map[*mutableSlice]struct{}
	healthy bool
	// load is the sum of per-replica loads across assigned slices.
	load float64
}

// computeLoad recomputes the resource load from its assigned slices.
func (rs *resourceState) recomputeLoad(lm *LoadMap) {
	var sum float64
	for s := range rs.slices {
		sum += s.perReplicaLoad(lm)
	}
	rs.load = sum
}

// newMutableFromPrevious materialises a working assignment from a previous
// snapshot; for the initial-assignment case the caller seeds slices itself.
func newMutableFromPrevious(prev *dicer.Assignment, cfg Config, lm LoadMap, gen dicer.Generation, resources Resources) *mutableAssignment {
	m := &mutableAssignment{
		gen:  gen,
		res:  make(map[dicer.Squid]*resourceState),
		load: lm,
		cfg:  cfg,
	}
	for _, r := range resources.Available {
		m.res[r] = &resourceState{squid: r, slices: make(map[*mutableSlice]struct{}), healthy: true}
	}
	for _, r := range resources.Unhealthy {
		m.res[r] = &resourceState{squid: r, slices: make(map[*mutableSlice]struct{}), healthy: false}
	}
	if prev != nil {
		for _, e := range prev.Entries() {
			ms := &mutableSlice{slice: e.Slice, prevGen: e.Generation, primaryRateLoad: e.PrimaryRateLoad}
			for _, r := range e.Resources {
				ms.replicas = append(ms.replicas, r)
				rs := m.res[r]
				if rs == nil {
					// resource present in previous but not in current resources at all
					rs = &resourceState{squid: r, slices: make(map[*mutableSlice]struct{}), healthy: false}
					m.res[r] = rs
				}
				rs.slices[ms] = struct{}{}
			}
			m.slices = append(m.slices, ms)
		}
	}
	for _, rs := range m.res {
		rs.recomputeLoad(&m.load)
	}
	m.sortSlices()
	return m
}

func (m *mutableAssignment) sortSlices() {
	sort.SliceStable(m.slices, func(i, j int) bool {
		return m.slices[i].slice.LowInclusive.Less(m.slices[j].slice.LowInclusive)
	})
}

// totalReplicas returns the count of replica edges.
func (m *mutableAssignment) totalReplicas() int {
	var n int
	for _, s := range m.slices {
		n += s.numReplicas()
	}
	return n
}

// availableResources returns the healthy resources in deterministic order.
func (m *mutableAssignment) availableResources() []*resourceState {
	out := make([]*resourceState, 0, len(m.res))
	for _, rs := range m.res {
		if rs.healthy {
			out = append(out, rs)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].squid.Address.URI < out[j].squid.Address.URI
	})
	return out
}

// unhealthyResources mirrors availableResources for unhealthy ones.
func (m *mutableAssignment) unhealthyResources() []*resourceState {
	out := make([]*resourceState, 0)
	for _, rs := range m.res {
		if !rs.healthy {
			out = append(out, rs)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].squid.Address.URI < out[j].squid.Address.URI
	})
	return out
}

// addReplica assigns r to s. Idempotent.
func (m *mutableAssignment) addReplica(s *mutableSlice, r dicer.Squid) {
	for _, existing := range s.replicas {
		if existing.Equal(r) {
			return
		}
	}
	s.replicas = append(s.replicas, r)
	if rs, ok := m.res[r]; ok {
		rs.slices[s] = struct{}{}
		rs.load += s.perReplicaLoad(&m.load)
	}
}

// removeReplica detaches r from s.
func (m *mutableAssignment) removeReplica(s *mutableSlice, r dicer.Squid) {
	for i, existing := range s.replicas {
		if existing.Equal(r) {
			s.replicas = append(s.replicas[:i], s.replicas[i+1:]...)
			break
		}
	}
	if rs, ok := m.res[r]; ok {
		delete(rs.slices, s)
		rs.recomputeLoad(&m.load)
	}
}

// toAssignment finalises the mutable state into an immutable [dicer.Assignment].
func (m *mutableAssignment) toAssignment() (*dicer.Assignment, error) {
	m.sortSlices()
	entries := make([]dicer.SliceAssignment, 0, len(m.slices))
	for _, s := range m.slices {
		if len(s.replicas) == 0 {
			continue
		}
		// Copy the replicas slice so callers can't mutate ours.
		rs := append([]dicer.Squid(nil), s.replicas...)
		sort.Slice(rs, func(i, j int) bool {
			return rs[i].Address.URI < rs[j].Address.URI
		})
		entries = append(entries, dicer.SliceAssignment{
			Slice:           s.slice,
			Resources:       rs,
			Generation:      m.gen,
			PrimaryRateLoad: s.load(&m.load),
		})
	}
	return dicer.NewAssignment(m.gen, dicer.Affinity, false, entries)
}
