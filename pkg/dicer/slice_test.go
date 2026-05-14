package dicer_test

import (
	"testing"

	"github.com/nilbot/dicer-go/pkg/dicer"
)

func keyN(n byte) dicer.SliceKey { return dicer.SliceKeyOf([]byte{n}) }

func TestSlice_NewSlice_Validates(t *testing.T) {
	if _, err := dicer.NewSlice(keyN(2), keyN(1)); err == nil {
		t.Fatal("expected error for inverted slice")
	}
	if _, err := dicer.NewSlice(keyN(1), keyN(1)); err == nil {
		t.Fatal("expected error for empty slice")
	}
	if _, err := dicer.NewSlice(dicer.Empty, dicer.Inf); err != nil {
		t.Fatalf("unexpected error for Full: %v", err)
	}
}

func TestSlice_ContainsKey(t *testing.T) {
	s := dicer.MustNewSlice(keyN(1), keyN(5))
	for k, want := range map[byte]bool{0: false, 1: true, 3: true, 4: true, 5: false, 6: false} {
		if got := s.ContainsKey(keyN(k)); got != want {
			t.Errorf("ContainsKey(%d)=%v want %v", k, got, want)
		}
	}
}

func TestSlice_Overlap_Adjoin_Intersect(t *testing.T) {
	a := dicer.MustNewSlice(keyN(1), keyN(5))
	b := dicer.MustNewSlice(keyN(3), keyN(7))
	c := dicer.MustNewSlice(keyN(5), keyN(9))
	d := dicer.MustNewSlice(keyN(7), keyN(9))

	if !a.Overlaps(b) {
		t.Error("a should overlap b")
	}
	if a.Overlaps(c) {
		t.Error("a should not overlap c")
	}
	if !a.Adjoins(c) {
		t.Error("a should adjoin c")
	}
	if a.Adjoins(d) {
		t.Error("a should not adjoin d")
	}

	got, ok := a.Intersect(b)
	if !ok {
		t.Fatal("Intersect(a,b) should be non-empty")
	}
	want := dicer.MustNewSlice(keyN(3), keyN(5))
	if got.Compare(want) != 0 {
		t.Errorf("Intersect(a,b) = %v want %v", got, want)
	}
	if _, ok := a.Intersect(d); ok {
		t.Error("Intersect(a,d) should be empty")
	}
}

func TestSlice_Full(t *testing.T) {
	if !dicer.Full.ContainsKey(dicer.Empty) {
		t.Error("Full must contain Empty")
	}
	if !dicer.Full.ContainsKey(keyN(0xff)) {
		t.Error("Full must contain 0xff")
	}
}
