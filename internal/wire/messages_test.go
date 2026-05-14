package wire_test

import (
	"testing"

	"github.com/nilbot/dicer-go/internal/wire"
	"github.com/nilbot/dicer-go/pkg/dicer"
)

func TestAssignment_RoundTrip(t *testing.T) {
	addr, _ := dicer.NewResourceAddress("pod://p0")
	sq := dicer.NewSquid(addr, "uid-0")
	gen := dicer.Generation{Incarnation: 1, Number: 42}
	a, err := dicer.NewAssignment(gen, dicer.Affinity, false, []dicer.SliceAssignment{
		{
			Slice:      dicer.MustNewSlice(dicer.Empty, dicer.SliceKeyOf([]byte{0x40})),
			Resources:  []dicer.Squid{sq},
			Generation: gen,
		},
		{
			Slice:      dicer.SliceAtLeast(dicer.SliceKeyOf([]byte{0x40})),
			Resources:  []dicer.Squid{sq},
			Generation: gen,
		},
	})
	if err != nil {
		t.Fatalf("NewAssignment: %v", err)
	}
	msg := wire.EncodeAssignment(a)
	decoded, err := wire.DecodeAssignment(msg)
	if err != nil {
		t.Fatalf("DecodeAssignment: %v", err)
	}
	if decoded.Generation != a.Generation {
		t.Errorf("gen mismatch: %v vs %v", decoded.Generation, a.Generation)
	}
	if len(decoded.Entries()) != len(a.Entries()) {
		t.Fatalf("entries: got %d want %d", len(decoded.Entries()), len(a.Entries()))
	}
	for i, e := range decoded.Entries() {
		want := a.Entries()[i]
		if e.Slice.Compare(want.Slice) != 0 {
			t.Errorf("slice[%d]: %v vs %v", i, e.Slice, want.Slice)
		}
		if e.Resources[0].UID != want.Resources[0].UID {
			t.Errorf("resource[%d]: %v vs %v", i, e.Resources, want.Resources)
		}
	}
}
