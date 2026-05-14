package dicer

import (
	"fmt"
	"testing"
)

// TestFingerprintDistribution_Strings verifies that string keys are
// well distributed across the byte-0 keyspace. FNV-1a is intentionally
// not avalanche-perfect on small consecutive integers; for that reason
// upstream recommends FarmHash. The interface here is intact — drop
// in a different builder if bytewise compatibility is required.
func TestFingerprintDistribution_Strings(t *testing.T) {
	buckets := map[byte]int{}
	for i := 0; i < 1000; i++ {
		k := NewFingerprintBuilder().PutString(fmt.Sprintf("user-%d", i)).Build()
		buckets[k.RawBytes()[0]]++
	}
	if len(buckets) < 200 {
		t.Errorf("expected wide distribution over byte 0, got %d distinct values", len(buckets))
	}
}
