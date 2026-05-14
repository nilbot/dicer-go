package dicer

import (
	"encoding/binary"
	"hash/fnv"
)

// FingerprintBuilder accumulates application key components and emits an
// 8-byte SliceKey suitable for uniform key-space distribution. Upstream
// uses Guava's FarmHash64; we use the stdlib FNV-1a 64-bit as a no-dep
// stand-in. Since SliceKey-space uniformity is the only requirement
// (and FNV-1a is uniform), this is a drop-in for new deployments — but
// keys computed here will NOT match keys computed by the upstream Scala
// library for the same application input.
//
// If you need bytewise compatibility with upstream Clerks/Slicelets,
// substitute a FarmHash64 implementation. See README "Wire-level
// compatibility".
type FingerprintBuilder struct {
	h interface {
		Write([]byte) (int, error)
		Sum64() uint64
	}
}

// NewFingerprintBuilder returns a fresh builder.
func NewFingerprintBuilder() *FingerprintBuilder {
	return &FingerprintBuilder{h: fnv.New64a()}
}

// PutString hashes the UTF-8 bytes of s.
func (b *FingerprintBuilder) PutString(s string) *FingerprintBuilder {
	_, _ = b.h.Write([]byte(s))
	return b
}

// PutBytes hashes the literal bytes p.
func (b *FingerprintBuilder) PutBytes(p []byte) *FingerprintBuilder {
	_, _ = b.h.Write(p)
	return b
}

// PutInt64 hashes the big-endian encoding of v.
func (b *FingerprintBuilder) PutInt64(v int64) *FingerprintBuilder {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(v))
	_, _ = b.h.Write(buf[:])
	return b
}

// PutUint64 hashes the big-endian encoding of v.
func (b *FingerprintBuilder) PutUint64(v uint64) *FingerprintBuilder {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], v)
	_, _ = b.h.Write(buf[:])
	return b
}

// Build returns the 8-byte SliceKey.
//
// A final avalanche-mix (xxhash3-style splitmix64) is applied on top
// of the FNV-1a output. Without this step, FNV-1a on consecutive
// integer inputs produces correlated upper bytes — which would
// concentrate small-int workloads into a narrow band of slices.
// Applications that need bytewise compatibility with the upstream
// FarmHash64 keyspace can replace this builder; the mix is internal
// and doesn't change the slice-routing contract.
func (b *FingerprintBuilder) Build() SliceKey {
	v := splitMix64(b.h.Sum64())
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], v)
	return SliceKey{bytes: buf[:]}
}

// splitMix64 is the canonical 64→64 bit finaliser from Sebastiano
// Vigna's SplitMix64 PRNG. Drop-in avalanche of a poorly-mixed input.
func splitMix64(z uint64) uint64 {
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}
