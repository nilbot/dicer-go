package algorithm

import "time"

// Constants mirror the upstream Algorithm.scala values verbatim.
const (
	// MinAvgSliceReplicas is the lower bound on total replicas /
	// numResources after merge.
	MinAvgSliceReplicas = 32
	// MaxAvgSliceReplicas is the upper bound on total replicas /
	// numResources after merge. The placement phase may temporarily
	// exceed this when replicating a very hot slice.
	MaxAvgSliceReplicas = MinAvgSliceReplicas * 2

	// EmptyResourcePenaltyMultiplier scales the bonus the placement
	// objective gives for filling an empty resource.
	EmptyResourcePenaltyMultiplier = 100.0

	// UndershootPenaltyCoefficient is the multiplier for resources
	// below their min desired load. Applied to (deficit ** 4).
	UndershootPenaltyCoefficient = 4.0

	// OvershootPenaltyCoefficient is the multiplier for resources
	// above their max desired load. Applied to (excess ** 16) — the
	// large exponent makes overshoot dominate undershoot in the
	// objective.
	OvershootPenaltyCoefficient = 16.0
)

// PlacementTimeout caps the greedy local search.
var PlacementTimeout = 30 * time.Second
