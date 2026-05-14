package algorithm_test

import (
	"testing"

	"github.com/nilbot/dicer-go/internal/algorithm"
	"github.com/nilbot/dicer-go/pkg/dicer"
)

func squid(name string) dicer.Squid {
	a, _ := dicer.NewResourceAddress("pod://" + name)
	return dicer.NewSquid(a, name+"-uid")
}

func mkConfig(maxLoadHint float64) dicer.TargetConfigFields {
	return dicer.TargetConfigFields{
		PrimaryRateMetric: dicer.LoadBalancingMetric{
			MaxLoadHint:            maxLoadHint,
			ImbalanceToleranceHint: "DEFAULT",
		},
	}
}

func TestNextPowerOfTwo_AndUniformPartition_Round(t *testing.T) {
	// Indirectly tested via initial assignment coverage.
	target, _ := dicer.NewTarget("demo")
	resources := algorithm.Resources{
		Available: []dicer.Squid{squid("p0"), squid("p1"), squid("p2")},
	}
	out, err := algorithm.Run(algorithm.Inputs{
		Target:     target,
		Config:     mkConfig(1000),
		Resources:  resources,
		Generation: dicer.Generation{Incarnation: 1, Number: 1},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Next == nil {
		t.Fatal("expected assignment")
	}
	// Cover [Empty, Inf) end-to-end.
	first := out.Next.Entries()[0]
	last := out.Next.Entries()[len(out.Next.Entries())-1]
	if !first.Slice.LowInclusive.Equal(dicer.Empty) {
		t.Errorf("first slice does not start at Empty: %v", first.Slice)
	}
	if last.Slice.HighExclusive.IsFinite() {
		t.Errorf("last slice does not end at Inf: %v", last.Slice)
	}
	// Each resource gets at least one replica.
	got := make(map[string]bool)
	for _, e := range out.Next.Entries() {
		for _, r := range e.Resources {
			got[r.UID] = true
		}
	}
	for _, want := range []string{"p0-uid", "p1-uid", "p2-uid"} {
		if !got[want] {
			t.Errorf("resource %s missing from assignment", want)
		}
	}
}

func TestRun_Deallocates_Unhealthy(t *testing.T) {
	target, _ := dicer.NewTarget("demo")
	gen1 := dicer.Generation{Incarnation: 1, Number: 1}
	gen2 := dicer.Generation{Incarnation: 1, Number: 2}
	// Build a previous assignment with p0, p1, p2.
	first, err := algorithm.Run(algorithm.Inputs{
		Target:     target,
		Config:     mkConfig(1000),
		Resources:  algorithm.Resources{Available: []dicer.Squid{squid("p0"), squid("p1"), squid("p2")}},
		Generation: gen1,
	})
	if err != nil {
		t.Fatalf("initial: %v", err)
	}
	// Now mark p2 unhealthy.
	second, err := algorithm.Run(algorithm.Inputs{
		Target: target,
		Config: mkConfig(1000),
		Resources: algorithm.Resources{
			Available: []dicer.Squid{squid("p0"), squid("p1")},
			Unhealthy: []dicer.Squid{squid("p2")},
		},
		Previous:   first.Next,
		Generation: gen2,
	})
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	for _, e := range second.Next.Entries() {
		for _, r := range e.Resources {
			if r.UID == "p2-uid" {
				t.Errorf("unhealthy resource still present in entry %v", e.Slice)
			}
		}
		if len(e.Resources) == 0 {
			t.Errorf("entry %v has no resources after deallocation", e.Slice)
		}
	}
}

func TestRun_ZeroResources_KeepsPrevious(t *testing.T) {
	target, _ := dicer.NewTarget("demo")
	gen1 := dicer.Generation{Incarnation: 1, Number: 1}
	first, _ := algorithm.Run(algorithm.Inputs{
		Target:     target,
		Config:     mkConfig(1000),
		Resources:  algorithm.Resources{Available: []dicer.Squid{squid("p0")}},
		Generation: gen1,
	})
	out, err := algorithm.Run(algorithm.Inputs{
		Target:     target,
		Config:     mkConfig(1000),
		Resources:  algorithm.Resources{Unhealthy: []dicer.Squid{squid("p0")}},
		Previous:   first.Next,
		Generation: dicer.Generation{Incarnation: 1, Number: 2},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Next != first.Next {
		t.Error("with zero resources, expected previous assignment to be returned unchanged")
	}
}

func TestImbalanceConstants(t *testing.T) {
	if algorithm.MinAvgSliceReplicas != 32 {
		t.Errorf("MinAvgSliceReplicas changed: %d", algorithm.MinAvgSliceReplicas)
	}
	if algorithm.MaxAvgSliceReplicas != 64 {
		t.Errorf("MaxAvgSliceReplicas changed: %d", algorithm.MaxAvgSliceReplicas)
	}
}
