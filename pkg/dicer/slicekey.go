package dicer

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
)

// HighSliceKey is the upper-bound type for a [Slice]: either a finite
// [SliceKey] or the [Inf] sentinel that sorts after all keys. Mirrors the
// upstream sealed trait of the same name.
type HighSliceKey interface {
	// IsFinite reports whether this is a finite [SliceKey].
	IsFinite() bool
	// AsFinite returns the finite key when IsFinite is true; otherwise it
	// panics. Use a type switch (or a guard with IsFinite) on the
	// boundary if recovery is required.
	AsFinite() SliceKey
	// Compare returns -1, 0, +1 with [Inf] greater than every finite key.
	Compare(HighSliceKey) int
	// String renders the key for logging.
	String() string

	isHighSliceKey() // sealed
}

// SliceKey is an opaque, byte-ordered key in the Dicer key space. Keys are
// values, not pointers — passing a SliceKey by value is cheap and avoids
// accidental aliasing of the underlying bytes.
//
// The zero value is the minimum key (the empty byte string). Construct
// non-trivial keys with [SliceKeyOf] or [SliceKeyFromHex]; for high-quality
// fingerprints use [NewFingerprintBuilder] (8-byte FarmHash64-equivalent
// output is the upstream-recommended shape).
type SliceKey struct {
	// bytes is the immutable key payload. The empty slice represents the
	// minimum key Empty/"".
	bytes []byte
}

// Empty is the minimum SliceKey ("").
var Empty = SliceKey{}

// SliceKeyOf wraps a copy of b in a SliceKey. The caller may mutate b
// after the call.
func SliceKeyOf(b []byte) SliceKey {
	if len(b) == 0 {
		return Empty
	}
	c := make([]byte, len(b))
	copy(c, b)
	return SliceKey{bytes: c}
}

// SliceKeyFromHex decodes a hex-encoded SliceKey produced by [SliceKey.String]
// for 8-byte (16-hex-char) fingerprints. For longer keys the upstream
// rendering escapes non-ASCII; that escape format is not parsed here.
func SliceKeyFromHex(s string) (SliceKey, error) {
	if s == "0x" {
		return Empty, nil
	}
	if len(s) >= 2 && s[:2] == "0x" {
		s = s[2:]
	}
	b, err := hex.DecodeString(s)
	if err != nil {
		return SliceKey{}, fmt.Errorf("dicer: parse slicekey: %w", err)
	}
	return SliceKey{bytes: b}, nil
}

// RawBytes returns the underlying byte slice. The returned slice aliases
// internal storage and MUST NOT be mutated by the caller. Mirrors upstream
// SliceKey.toRawBytes.
func (k SliceKey) RawBytes() []byte { return k.bytes }

// Len returns the number of bytes in the key.
func (k SliceKey) Len() int { return len(k.bytes) }

// IsFinite reports whether k is a finite SliceKey (always true). Required
// to satisfy [HighSliceKey].
func (k SliceKey) IsFinite() bool { return true }

// AsFinite returns k unchanged.
func (k SliceKey) AsFinite() SliceKey { return k }

func (k SliceKey) isHighSliceKey() {}

// Compare returns the lexicographic ordering of k and other. Compare against
// the [Inf] sentinel always returns -1.
func (k SliceKey) Compare(other HighSliceKey) int {
	switch o := other.(type) {
	case SliceKey:
		return bytes.Compare(k.bytes, o.bytes)
	case infinitySliceKey:
		return -1
	}
	return bytes.Compare(k.bytes, other.AsFinite().bytes)
}

// CompareKey is a typed variant of [SliceKey.Compare] for two finite keys.
// Useful in hot paths to avoid the interface boxing of [HighSliceKey].
func (k SliceKey) CompareKey(other SliceKey) int {
	return bytes.Compare(k.bytes, other.bytes)
}

// Equal reports whether k and other are bytewise equal.
func (k SliceKey) Equal(other SliceKey) bool {
	return bytes.Equal(k.bytes, other.bytes)
}

// Less reports whether k sorts strictly before other.
func (k SliceKey) Less(other SliceKey) bool {
	return bytes.Compare(k.bytes, other.bytes) < 0
}

// String renders the SliceKey for human consumption. 8-byte keys are
// printed as 0x<16 hex digits> following the upstream convention for
// FarmHash64 fingerprints. 9-byte keys ending in a trailing 0 byte are
// rendered with a "\0" suffix, mirroring the upstream marker for
// hot-key isolation. Longer keys are printed hex-encoded.
func (k SliceKey) String() string {
	switch {
	case len(k.bytes) == 0:
		return "0x"
	case len(k.bytes) == 8:
		return "0x" + hex.EncodeToString(k.bytes)
	case len(k.bytes) == 9 && k.bytes[8] == 0:
		return "0x" + hex.EncodeToString(k.bytes[:8]) + `\0`
	default:
		return "0x" + hex.EncodeToString(k.bytes)
	}
}

// infinitySliceKey is the singleton sentinel that sorts after every
// finite SliceKey. Use the package-level [Inf].
type infinitySliceKey struct{}

// Inf is the +∞ upper bound for [Slice.atLeast]. It satisfies
// [HighSliceKey] but is not a [SliceKey] — checks should go through
// [HighSliceKey.IsFinite].
var Inf HighSliceKey = infinitySliceKey{}

func (infinitySliceKey) IsFinite() bool { return false }

func (infinitySliceKey) AsFinite() SliceKey {
	panic("dicer: Inf is not finite")
}

func (infinitySliceKey) isHighSliceKey() {}

func (infinitySliceKey) Compare(other HighSliceKey) int {
	if _, ok := other.(infinitySliceKey); ok {
		return 0
	}
	return 1
}

func (infinitySliceKey) String() string { return "∞" }

// CompareHigh is the canonical 3-way comparator over [HighSliceKey].
func CompareHigh(a, b HighSliceKey) int { return a.Compare(b) }

// errInvalid is reused for slice/range construction errors.
var errInvalid = errors.New("dicer: invalid slice")
