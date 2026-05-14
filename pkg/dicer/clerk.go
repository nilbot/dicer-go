package dicer

import (
	"context"
	"time"
)

// Clerk is the client-side library. Given a [SliceKey], it returns the
// [Squid] (pod) currently routing that key. Implementations watch the
// Slicelet (with Assigner fall-back) and publish updates via
// sync/atomic.Pointer; the lookup path is a single binary search and is
// safe under heavy concurrency.
//
// Mirrors the upstream `Clerk[Stub]` class, minus the stub-factory
// generic — Go consumers wrap the returned [Squid] in their own factory.
type Clerk interface {
	// SquidForKey returns one of the replicas currently assigned to k.
	// When multiple replicas exist, the implementation chooses one
	// (round-robin in the default implementation) to spread load.
	// ok=false signals the clerk has not yet received its first
	// assignment.
	SquidForKey(ctx context.Context, k SliceKey) (replica Squid, ok bool)

	// AwaitReady blocks until the initial assignment has arrived or
	// ctx is cancelled.
	AwaitReady(ctx context.Context) error

	// AssignedSlices returns the slices currently known to this clerk.
	// The returned slice aliases internal storage and must not be
	// mutated. Returns nil if no assignment has been received yet.
	AssignedSlices() []SliceAssignment

	// Close releases watch streams and underlying connections.
	Close() error
}

// ClerkConfig configures the client-side library.
type ClerkConfig struct {
	// TargetName identifies the sharded service. RFC 1123 conformant.
	TargetName string
	// SliceletHost is the bootstrap Slicelet endpoint (cluster IP).
	SliceletHost string
	// AssignerHost is the fall-back Assigner endpoint, used when the
	// Slicelet watch stream is unhealthy.
	AssignerHost string
	// WatchTimeout bounds an individual watch RPC's idle period.
	// Defaults to 30s when zero.
	WatchTimeout time.Duration
	// ClientUUID is an optional identifier for this Clerk; defaults
	// to a random UUID at construction time when empty.
	ClientUUID string
}
