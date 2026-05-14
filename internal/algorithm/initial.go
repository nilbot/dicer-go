package algorithm

import (
	"encoding/binary"
	"fmt"
	"math/bits"
	"sort"

	"github.com/nilbot/dicer-go/pkg/dicer"
)

// generateInitial mirrors upstream InitialAssignmentAlgorithm.
//
// Algorithm:
//  1. Choose minReplicas := min(configMinReplicas, numResources).
//  2. Pick the number of base slices N as a power of two such that
//     N * minReplicas ∈ [numResources * MinAvgSliceReplicas,
//     numResources * MaxAvgSliceReplicas].
//  3. Divide the keyspace into N equal sections using 32-bit-aligned
//     boundaries.
//  4. Round-robin assign minReplicas resources to each slice.
func generateInitial(target dicer.Target, cfg Config, resources Resources, gen dicer.Generation) (*dicer.Assignment, error) {
	if len(resources.Available) == 0 {
		return nil, fmt.Errorf("dicer: generateInitial requires at least one available resource")
	}
	numResources := len(resources.Available)
	minReplicas := cfg.MinReplicas
	if minReplicas > numResources {
		minReplicas = numResources
	}
	if minReplicas < 1 {
		minReplicas = 1
	}

	// minSliceReplicaCount = numResources * MIN_AVG_SLICE_REPLICAS
	minReplicaCount := numResources * MinAvgSliceReplicas
	minSliceCount := (minReplicaCount + minReplicas - 1) / minReplicas
	sliceCount := nextPowerOfTwo(minSliceCount)
	if sliceCount < 1 {
		sliceCount = 1
	}

	slices := uniformPartition(sliceCount)
	sorted := make([]dicer.Squid, len(resources.Available))
	copy(sorted, resources.Available)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Address.URI < sorted[j].Address.URI
	})

	entries := make([]dicer.SliceAssignment, 0, sliceCount)
	cursor := 0
	for _, s := range slices {
		seen := make(map[string]struct{}, minReplicas)
		replicas := make([]dicer.Squid, 0, minReplicas)
		for len(replicas) < minReplicas {
			r := sorted[cursor%len(sorted)]
			cursor++
			if _, dup := seen[r.Address.URI]; dup {
				continue
			}
			seen[r.Address.URI] = struct{}{}
			replicas = append(replicas, r)
		}
		entries = append(entries, dicer.SliceAssignment{
			Slice:           s,
			Resources:       replicas,
			Generation:      gen,
			PrimaryRateLoad: 0,
		})
	}
	return dicer.NewAssignment(gen, dicer.Affinity, false, entries)
}

// nextPowerOfTwo returns the smallest power of two ≥ n. For n ≤ 0
// returns 1.
func nextPowerOfTwo(n int) int {
	if n <= 1 {
		return 1
	}
	return 1 << bits.Len(uint(n-1))
}

// uniformPartition returns sliceCount slices spanning [Empty, Inf)
// with boundaries derived from the high 32 bits of the uint64 keyspace
// (so each boundary key is a 4-byte big-endian SliceKey). The first
// boundary is Empty and the last high bound is Inf.
func uniformPartition(sliceCount int) []dicer.Slice {
	if sliceCount <= 0 {
		return []dicer.Slice{dicer.Full}
	}
	step := uint64(1<<32) / uint64(sliceCount)
	if step == 0 {
		step = 1
	}
	slices := make([]dicer.Slice, 0, sliceCount)
	prev := dicer.Empty
	for i := 1; i < sliceCount; i++ {
		bound := uint64(i) * step
		key := boundaryKey(bound)
		slices = append(slices, dicer.MustNewSlice(prev, key))
		prev = key
	}
	slices = append(slices, dicer.SliceAtLeast(prev))
	return slices
}

// boundaryKey produces a 4-byte SliceKey from the low 32 bits of v.
// (The full 32 bits ensures uniformly-spaced boundaries when
// uniformPartition's step fits in 32 bits.)
func boundaryKey(v uint64) dicer.SliceKey {
	var buf [4]byte
	binary.BigEndian.PutUint32(buf[:], uint32(v))
	return dicer.SliceKeyOf(buf[:])
}
