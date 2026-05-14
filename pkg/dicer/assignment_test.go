package dicer_test

import (
	"testing"

	"github.com/nilbot/dicer-go/pkg/dicer"
)

func squid(name string) dicer.Squid {
	a, _ := dicer.NewResourceAddress("pod://" + name)
	return dicer.NewSquid(a, name+"-uid")
}

func gen(num uint64) dicer.Generation {
	return dicer.Generation{Incarnation: 1, Number: num}
}

func TestAssignment_RequiresFullCover(t *testing.T) {
	// gap between [Empty,A) and [B,Inf): A != B
	a := dicer.SliceAssignment{
		Slice:      dicer.MustNewSlice(dicer.Empty, keyN(0x40)),
		Resources:  []dicer.Squid{squid("p0")},
		Generation: gen(10),
	}
	b := dicer.SliceAssignment{
		Slice:      dicer.SliceAtLeast(keyN(0x80)),
		Resources:  []dicer.Squid{squid("p0")},
		Generation: gen(10),
	}
	if _, err := dicer.NewAssignment(gen(10), dicer.Affinity, false, []dicer.SliceAssignment{a, b}); err == nil {
		t.Fatal("expected gap detection error")
	}
}

func TestAssignment_LookUp(t *testing.T) {
	entries := []dicer.SliceAssignment{
		{
			Slice:      dicer.MustNewSlice(dicer.Empty, keyN(0x40)),
			Resources:  []dicer.Squid{squid("p0")},
			Generation: gen(10),
		},
		{
			Slice:      dicer.MustNewSlice(keyN(0x40), keyN(0x80)),
			Resources:  []dicer.Squid{squid("p1")},
			Generation: gen(10),
		},
		{
			Slice:      dicer.SliceAtLeast(keyN(0x80)),
			Resources:  []dicer.Squid{squid("p2")},
			Generation: gen(10),
		},
	}
	a, err := dicer.NewAssignment(gen(10), dicer.Affinity, false, entries)
	if err != nil {
		t.Fatalf("NewAssignment: %v", err)
	}
	cases := []struct {
		key  byte
		want string
	}{
		{0x00, "p0"},
		{0x39, "p0"},
		{0x40, "p1"},
		{0x7f, "p1"},
		{0x80, "p2"},
		{0xff, "p2"},
	}
	for _, c := range cases {
		got := a.LookUp(keyN(c.key))
		if got.Resources[0].UID != c.want+"-uid" {
			t.Errorf("LookUp(%x) = %v want %s", c.key, got.Resources[0].UID, c.want)
		}
	}
}

func TestAssignment_RejectsEmptyGeneration(t *testing.T) {
	e := dicer.SliceAssignment{
		Slice:      dicer.Full,
		Resources:  []dicer.Squid{squid("p0")},
		Generation: dicer.EmptyGeneration,
	}
	if _, err := dicer.NewAssignment(dicer.EmptyGeneration, dicer.Affinity, false,
		[]dicer.SliceAssignment{e}); err == nil {
		t.Fatal("expected error for empty generation")
	}
}

func TestAssignment_StrongRequiresNonLoose(t *testing.T) {
	e := dicer.SliceAssignment{
		Slice:      dicer.Full,
		Resources:  []dicer.Squid{squid("p0")},
		Generation: gen(10),
	}
	// Generation incarnation=1 is loose; Strong should fail.
	if _, err := dicer.NewAssignment(gen(10), dicer.Strong, false,
		[]dicer.SliceAssignment{e}); err == nil {
		t.Fatal("Strong mode with loose incarnation must be rejected")
	}
	// With incarnation=2 (non-loose), Strong is allowed.
	g := dicer.Generation{Incarnation: 2, Number: 10}
	e.Generation = g
	if _, err := dicer.NewAssignment(g, dicer.Strong, false,
		[]dicer.SliceAssignment{e}); err != nil {
		t.Fatalf("Strong with non-loose incarnation should succeed: %v", err)
	}
}

func TestGeneration_OrderingAndNext(t *testing.T) {
	a := dicer.Generation{Incarnation: 1, Number: 5}
	b := dicer.Generation{Incarnation: 1, Number: 6}
	c := dicer.Generation{Incarnation: 2, Number: 0}
	if !b.After(a) {
		t.Error("b should be > a")
	}
	if !c.After(b) {
		t.Error("c should be > b (higher incarnation)")
	}
	if a.After(b) {
		t.Error("a should not be > b")
	}
}

func TestIncarnation_LooseNonLoose(t *testing.T) {
	cases := []struct {
		v        uint64
		nonLoose bool
	}{
		{0, false}, // MIN, loose
		{1, false}, // odd, loose
		{2, true},  // even, non-loose
		{3, false},
		{4, true},
	}
	for _, c := range cases {
		i := dicer.Incarnation(c.v)
		if got := i.IsNonLoose(); got != c.nonLoose {
			t.Errorf("Incarnation(%d).IsNonLoose() = %v want %v", c.v, got, c.nonLoose)
		}
	}
}
