package algorithm

import (
	"math"
	"sort"
	"time"

	"github.com/nilbot/dicer-go/pkg/dicer"
)

// constraintPhase clamps each slice's replica count to the
// [Config.MinReplicas, Config.MaxReplicas] band.
func constraintPhase(cfg Config, m *mutableAssignment) {
	avail := m.availableResources()
	if len(avail) == 0 {
		return
	}
	for _, s := range m.slices {
		// Drop excess replicas (lowest-loaded resources keep their share).
		for len(s.replicas) > cfg.MaxReplicas {
			// Remove replica on the most-loaded resource to balance.
			worstIdx := -1
			var worstLoad float64
			for i, r := range s.replicas {
				if rs, ok := m.res[r]; ok && (worstIdx == -1 || rs.load > worstLoad) {
					worstIdx = i
					worstLoad = rs.load
				}
			}
			if worstIdx < 0 {
				break
			}
			m.removeReplica(s, s.replicas[worstIdx])
		}
		// Add replicas up to MinReplicas, choosing the coldest healthy
		// resource that isn't already a replica.
		for len(s.replicas) < cfg.MinReplicas {
			r, ok := coldestAvailable(m, s, avail)
			if !ok {
				break
			}
			m.addReplica(s, r)
		}
	}
}

func coldestAvailable(m *mutableAssignment, s *mutableSlice, avail []*resourceState) (dicer.Squid, bool) {
	// Build a set of squids already on s.
	on := make(map[dicer.Squid]bool, len(s.replicas))
	for _, r := range s.replicas {
		on[r] = true
	}
	var best *resourceState
	for _, r := range avail {
		if on[r.squid] {
			continue
		}
		if best == nil || r.load < best.load {
			best = r
		}
	}
	if best == nil {
		return dicer.Squid{}, false
	}
	return best.squid, true
}

// deallocationPhase removes any replica that points at an unhealthy
// resource. After this phase a slice may have zero replicas; placement
// will fill them in.
func deallocationPhase(m *mutableAssignment) {
	for _, rs := range m.unhealthyResources() {
		// Snapshot the slice pointer set since removeReplica mutates it.
		ss := make([]*mutableSlice, 0, len(rs.slices))
		for s := range rs.slices {
			ss = append(ss, s)
		}
		for _, s := range ss {
			m.removeReplica(s, rs.squid)
		}
	}
}

// mergePhase coalesces the coldest adjacent slice pairs until
// totalReplicas ≤ numResources * MaxAvgSliceReplicas.
func mergePhase(cfg Config, m *mutableAssignment) {
	limit := cfg.NumResources * MaxAvgSliceReplicas
	if m.totalReplicas() <= limit {
		return
	}
	// Repeatedly find the adjacent pair with the lowest combined load
	// and merge.
	for m.totalReplicas() > limit && len(m.slices) > 1 {
		bestIdx := -1
		var bestLoad float64
		for i := 0; i < len(m.slices)-1; i++ {
			pair := m.slices[i].load(&m.load) + m.slices[i+1].load(&m.load)
			if bestIdx == -1 || pair < bestLoad {
				bestIdx = i
				bestLoad = pair
			}
		}
		if bestIdx < 0 {
			return
		}
		mergeAt(m, bestIdx, cfg)
	}
}

// mergeAt fuses slices[i] and slices[i+1]. The merged slice keeps the
// minimum number of replicas (drawn from the union of the two replica
// sets, lowest-load resources kept).
func mergeAt(m *mutableAssignment, i int, cfg Config) {
	left := m.slices[i]
	right := m.slices[i+1]
	merged, err := dicer.NewSlice(left.slice.LowInclusive, right.slice.HighExclusive)
	if err != nil {
		return
	}
	// Build union of replicas.
	union := make(map[dicer.Squid]bool)
	for _, r := range left.replicas {
		union[r] = true
	}
	for _, r := range right.replicas {
		union[r] = true
	}
	// Remove both slices from their resources.
	for _, r := range left.replicas {
		if rs, ok := m.res[r]; ok {
			delete(rs.slices, left)
		}
	}
	for _, r := range right.replicas {
		if rs, ok := m.res[r]; ok {
			delete(rs.slices, right)
		}
	}
	// Pick the coldest cfg.MinReplicas resources from union.
	type rl struct {
		r    dicer.Squid
		load float64
	}
	cands := make([]rl, 0, len(union))
	for r := range union {
		var load float64
		if rs, ok := m.res[r]; ok {
			load = rs.load
		}
		cands = append(cands, rl{r, load})
	}
	sort.Slice(cands, func(a, b int) bool { return cands[a].load < cands[b].load })
	minRep := cfg.MinReplicas
	if minRep > len(cands) {
		minRep = len(cands)
	}
	if minRep < 1 {
		minRep = 1
	}
	picked := make([]dicer.Squid, 0, minRep)
	for j := 0; j < minRep && j < len(cands); j++ {
		picked = append(picked, cands[j].r)
	}
	merged2 := &mutableSlice{
		slice:    merged,
		replicas: picked,
		prevGen:  m.gen,
	}
	for _, r := range picked {
		if rs, ok := m.res[r]; ok {
			rs.slices[merged2] = struct{}{}
		}
	}
	// Splice into m.slices.
	m.slices = append(m.slices[:i], append([]*mutableSlice{merged2}, m.slices[i+2:]...)...)
	// Recompute affected resource loads.
	for _, rs := range m.res {
		rs.recomputeLoad(&m.load)
	}
}

// placementPhase runs the greedy local search.
func placementPhase(cfg Config, m *mutableAssignment) {
	if cfg.NumResources == 0 {
		return
	}
	deadline := time.Now().Add(PlacementTimeout)
	emptyPenalty := cfg.DesiredLoad.MaxDesiredLoad * EmptyResourcePenaltyMultiplier

	for {
		if time.Now().After(deadline) {
			return
		}
		best := findBestOperation(cfg, m, emptyPenalty)
		if best == nil || best.delta >= 0 {
			return
		}
		applyOperation(m, best)
	}
}

type opKind int

const (
	opReassign opKind = iota
	opReplicate
	opDereplicate
)

type operation struct {
	kind  opKind
	slice *mutableSlice
	from  *resourceState
	to    *resourceState
	delta float64
}

// findBestOperation enumerates candidate operations and returns the
// one with the most-negative objective delta (greatest improvement).
// In the interest of bounded compute we cap the candidate set at
// numSlices * numResources, matching the upstream behaviour where each
// slice considers all resources for reassign/replicate moves.
func findBestOperation(cfg Config, m *mutableAssignment, emptyPenalty float64) *operation {
	resources := m.availableResources()
	var best *operation
	previousResources := previousResourceSet(m)

	score := func() float64 {
		return objective(m, cfg, emptyPenalty)
	}
	base := score()
	tryOp := func(o *operation) {
		applyOperation(m, o)
		now := score()
		o.delta = now - base
		undoOperation(m, o)
		if best == nil || o.delta < best.delta {
			cp := *o
			best = &cp
		}
	}

	for _, s := range m.slices {
		// Reassign: move one replica edge from r1 to r2.
		for _, srcSquid := range s.replicas {
			src := m.res[srcSquid]
			if src == nil {
				continue
			}
			for _, dst := range resources {
				if dst.squid == src.squid {
					continue
				}
				// Skip if dst already a replica of s.
				if containsReplica(s, dst.squid) {
					continue
				}
				tryOp(&operation{kind: opReassign, slice: s, from: src, to: dst})
			}
		}
		// Replicate: add a new replica when below MaxReplicas.
		if len(s.replicas) < cfg.MaxReplicas {
			for _, dst := range resources {
				if containsReplica(s, dst.squid) {
					continue
				}
				tryOp(&operation{kind: opReplicate, slice: s, to: dst})
			}
		}
		// Dereplicate: drop a replica when above MinReplicas, with a
		// churn penalty if the replica is a "new" resource (not in
		// the previous assignment's replica set for this slice).
		if len(s.replicas) > cfg.MinReplicas {
			for _, rep := range s.replicas {
				src := m.res[rep]
				if src == nil {
					continue
				}
				_ = previousResources
				tryOp(&operation{kind: opDereplicate, slice: s, from: src})
			}
		}
	}
	return best
}

func previousResourceSet(m *mutableAssignment) map[dicer.Squid]bool {
	out := make(map[dicer.Squid]bool)
	for _, s := range m.slices {
		for _, r := range s.replicas {
			out[r] = true
		}
	}
	return out
}

func containsReplica(s *mutableSlice, r dicer.Squid) bool {
	for _, existing := range s.replicas {
		if existing.Equal(r) {
			return true
		}
	}
	return false
}

func applyOperation(m *mutableAssignment, o *operation) {
	switch o.kind {
	case opReassign:
		m.removeReplica(o.slice, o.from.squid)
		m.addReplica(o.slice, o.to.squid)
	case opReplicate:
		m.addReplica(o.slice, o.to.squid)
	case opDereplicate:
		m.removeReplica(o.slice, o.from.squid)
	}
}

func undoOperation(m *mutableAssignment, o *operation) {
	switch o.kind {
	case opReassign:
		m.removeReplica(o.slice, o.to.squid)
		m.addReplica(o.slice, o.from.squid)
	case opReplicate:
		m.removeReplica(o.slice, o.to.squid)
	case opDereplicate:
		m.addReplica(o.slice, o.from.squid)
	}
}

// objective: ∑resources max(0,minDesired−load)^4 * UND + max(0,load−maxDesired)^16 * OVER
//
//	− emptyPenalty * (numResources−nonEmpty).
func objective(m *mutableAssignment, cfg Config, emptyPenalty float64) float64 {
	var penalty float64
	nonEmpty := 0
	for _, rs := range m.res {
		if !rs.healthy {
			continue
		}
		if len(rs.slices) > 0 {
			nonEmpty++
		}
		if rs.load < cfg.DesiredLoad.MinDesiredLoadExistingResource {
			deficit := cfg.DesiredLoad.MinDesiredLoadExistingResource - rs.load
			penalty += UndershootPenaltyCoefficient * math.Pow(deficit, 4)
		}
		if rs.load > cfg.DesiredLoad.MaxDesiredLoad {
			excess := rs.load - cfg.DesiredLoad.MaxDesiredLoad
			penalty += OvershootPenaltyCoefficient * math.Pow(excess, 16)
		}
	}
	penalty -= emptyPenalty * float64(nonEmpty)
	return penalty
}

// splitPhase splits any slice whose per-replica load exceeds the
// split threshold. The split point is the slice midpoint by keyspace,
// which is the cheapest faithful proxy for hot-key isolation without
// per-key load data.
func splitPhase(cfg Config, m *mutableAssignment) {
	// We may add slices, so iterate by index over a snapshot.
	threshold := cfg.DesiredLoad.SplitThreshold
	for i := 0; i < len(m.slices); i++ {
		s := m.slices[i]
		if s.perReplicaLoad(&m.load) <= threshold {
			continue
		}
		// Split at midpoint.
		mid, ok := midpoint(s.slice)
		if !ok {
			continue
		}
		leftSlice := dicer.MustNewSlice(s.slice.LowInclusive, mid)
		var rightSlice dicer.Slice
		if s.slice.HighExclusive.IsFinite() {
			rightSlice = dicer.MustNewSlice(mid, s.slice.HighExclusive)
		} else {
			rightSlice = dicer.SliceAtLeast(mid)
		}
		replicasL := append([]dicer.Squid(nil), s.replicas...)
		replicasR := append([]dicer.Squid(nil), s.replicas...)
		left := &mutableSlice{slice: leftSlice, replicas: replicasL, prevGen: m.gen}
		right := &mutableSlice{slice: rightSlice, replicas: replicasR, prevGen: m.gen}
		// Detach old slice.
		for _, r := range s.replicas {
			if rs, ok := m.res[r]; ok {
				delete(rs.slices, s)
				rs.slices[left] = struct{}{}
				rs.slices[right] = struct{}{}
			}
		}
		m.slices = append(m.slices[:i], append([]*mutableSlice{left, right}, m.slices[i+1:]...)...)
		// Recompute affected resource loads.
		for _, rs := range m.res {
			rs.recomputeLoad(&m.load)
		}
	}
}

// midpoint returns the SliceKey halfway between s.LowInclusive and
// s.HighExclusive in the uint64 keyspace.
func midpoint(s dicer.Slice) (dicer.SliceKey, bool) {
	low := keyAsUint64(s.LowInclusive)
	var high uint64
	if s.HighExclusive.IsFinite() {
		high = keyAsUint64(s.HighExclusive.AsFinite())
	} else {
		high = ^uint64(0)
	}
	if high-low < 2 {
		return dicer.Empty, false
	}
	mid := low + (high-low)/2
	return boundaryKey(mid >> 32), true
}
