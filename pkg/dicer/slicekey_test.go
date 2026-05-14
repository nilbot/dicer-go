package dicer_test

import (
	"testing"

	"github.com/nilbot/dicer-go/pkg/dicer"
)

func TestSliceKey_Ordering(t *testing.T) {
	cases := []struct {
		name string
		a, b dicer.SliceKey
		want int
	}{
		{"empty-empty", dicer.Empty, dicer.Empty, 0},
		{"empty < short", dicer.Empty, dicer.SliceKeyOf([]byte{0}), -1},
		{"prefix < longer", dicer.SliceKeyOf([]byte{1, 2}), dicer.SliceKeyOf([]byte{1, 2, 3}), -1},
		{"sorts by byte 0xff > 0x01", dicer.SliceKeyOf([]byte{0xff}), dicer.SliceKeyOf([]byte{1}), 1},
		{"equal multi-byte", dicer.SliceKeyOf([]byte{1, 2, 3}), dicer.SliceKeyOf([]byte{1, 2, 3}), 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.a.CompareKey(tc.b); got != tc.want {
				t.Fatalf("CompareKey(%v,%v) = %d, want %d", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

func TestSliceKey_InfSentinel(t *testing.T) {
	if dicer.Inf.IsFinite() {
		t.Fatal("Inf must not be finite")
	}
	if got := dicer.Inf.Compare(dicer.Inf); got != 0 {
		t.Fatalf("Inf.Compare(Inf) = %d", got)
	}
	if got := dicer.Inf.Compare(dicer.Empty); got != 1 {
		t.Fatalf("Inf.Compare(Empty) = %d, want 1", got)
	}
	if got := dicer.Empty.Compare(dicer.Inf); got != -1 {
		t.Fatalf("Empty.Compare(Inf) = %d, want -1", got)
	}
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("Inf.AsFinite must panic")
		}
	}()
	_ = dicer.Inf.AsFinite()
}

func TestSliceKey_HexRoundTrip(t *testing.T) {
	k := dicer.NewFingerprintBuilder().PutString("user-").PutInt64(12345).Build()
	parsed, err := dicer.SliceKeyFromHex(k.String())
	if err != nil {
		t.Fatalf("SliceKeyFromHex: %v", err)
	}
	if !parsed.Equal(k) {
		t.Fatalf("round trip mismatch: %v != %v", parsed, k)
	}
}

func TestFingerprintBuilder_Stable(t *testing.T) {
	a := dicer.NewFingerprintBuilder().PutString("foo").PutInt64(1).Build()
	b := dicer.NewFingerprintBuilder().PutString("foo").PutInt64(1).Build()
	if !a.Equal(b) {
		t.Fatalf("fingerprint is not deterministic")
	}
	c := dicer.NewFingerprintBuilder().PutString("foo").PutInt64(2).Build()
	if a.Equal(c) {
		t.Fatalf("different inputs collided")
	}
	if a.Len() != 8 {
		t.Fatalf("fingerprint must be 8 bytes, got %d", a.Len())
	}
}
