package algorithm

import (
	"fmt"
	"github.com/nilbot/dicer-go/pkg/dicer"
	"testing"
)

func TestKeyDistDebug(t *testing.T) {
	target, _ := dicer.NewTarget("demo")
	resources := Resources{
		Available: []dicer.Squid{
			func() dicer.Squid { a, _ := dicer.NewResourceAddress("pod://p0"); return dicer.NewSquid(a, "p0") }(),
			func() dicer.Squid { a, _ := dicer.NewResourceAddress("pod://p1"); return dicer.NewSquid(a, "p1") }(),
		},
	}
	out, _ := Run(Inputs{
		Target:     target,
		Config:     dicer.TargetConfigFields{PrimaryRateMetric: dicer.LoadBalancingMetric{MaxLoadHint: 30000}},
		Resources:  resources,
		Generation: dicer.Generation{Incarnation: 1, Number: 1},
	})
	counts := map[string]int{}
	for _, e := range out.Next.Entries() {
		for _, r := range e.Resources {
			counts[r.UID]++
		}
	}
	fmt.Printf("slices per resource: %v\n", counts)
	hits := map[string]int{}
	for i := 0; i < 100; i++ {
		k := dicer.NewFingerprintBuilder().PutInt64(int64(i)).Build()
		entry := out.Next.LookUp(k)
		hits[entry.Resources[0].UID]++
	}
	fmt.Printf("lookups: %v\n", hits)
	for i := 0; i < 5; i++ {
		e := out.Next.Entries()[i]
		fmt.Printf("slice[%d]: %s -> %v\n", i, e.Slice, e.Resources[0].UID)
	}
	for i := len(out.Next.Entries()) - 3; i < len(out.Next.Entries()); i++ {
		e := out.Next.Entries()[i]
		fmt.Printf("slice[%d]: %s -> %v\n", i, e.Slice, e.Resources[0].UID)
	}
	t.Logf("done")
}
