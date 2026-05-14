// Package algorithm implements the multi-phase Dicer assignment generator.
//
// Faithful Go port of upstream dicer/assigner/algorithm/src/*.scala. The
// phase ordering, constants, and objective function are preserved; the
// data structures are reorganised around Go's value semantics. The
// algorithm runs single-threaded on a goroutine owned by the
// AssignmentGenerator and MUST NOT block on I/O.
//
// Phases:
//
//  1. Constraint  — clamp replica counts per [KeyReplicationConfig]
//  2. Deallocate  — drop replicas on unhealthy resources
//  3. Merge       — coalesce the coldest adjacent slice pairs until
//     totalReplicas ≤ numResources × MaxAvgSliceReplicas
//  4. Place       — greedy local search over (reassign, replicate,
//     dereplicate) operations minimising the objective
//     (sum of per-resource undershoot⁴ + overshoot¹⁶
//     penalties, plus a 100× empty-resource bonus)
//  5. Split       — split any slice whose per-replica load exceeds the
//     split threshold, isolating hot keys onto their own
//     slice
//
// Constants are visible to tests via the package-level vars below.
package algorithm
