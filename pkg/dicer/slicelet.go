package dicer

import (
	"context"
	"time"
)

// SliceKeyHandle is the per-request token used to (a) check whether a
// key has been continuously assigned to this server for the lifetime
// of the operation, and (b) accumulate per-key load.
//
// Callers must Close the handle at the end of the operation. Implements
// io.Closer.
type SliceKeyHandle interface {
	// Key returns the key this handle was created for.
	Key() SliceKey
	// IsAssignedContinuously returns true iff the key has been
	// continuously assigned to this server since [Slicelet.CreateHandle].
	// See upstream SliceKeyHandle.isAssignedContinuously for caveats.
	IsAssignedContinuously() bool
	// IncrementLoadBy adds non-negative load to the per-key counter.
	IncrementLoadBy(v float64)
	// Close marks the operation complete.
	Close() error
}

// SliceletListener is informed asynchronously when the assignment
// changes. Calls are serialised: the next call will not begin until
// the previous one returns.
type SliceletListener interface {
	OnAssignmentUpdated(ctx context.Context, snapshot *Assignment)
}

// Slicelet is the server-side library. It (a) accepts handles for
// in-flight requests, (b) watches its assignment from the Assigner and
// republishes it for Clerks (fan-out), and (c) reports accumulated load
// upstream.
type Slicelet interface {
	// Start begins serving the Slicelet RPC and dials the Assigner.
	// Listener is optional; pass nil if there's nothing to do on
	// assignment-change events.
	Start(ctx context.Context, selfPort int, listener SliceletListener) error

	// CreateHandle returns a [SliceKeyHandle] for k. Callers MUST Close
	// the handle.
	CreateHandle(k SliceKey) SliceKeyHandle

	// AssignedSlices returns the [Slice]s currently assigned to this
	// server. The returned slice aliases internal storage; do not
	// mutate.
	AssignedSlices() []Slice

	// Squid returns this slicelet's identity. Available after Start.
	Squid() Squid

	// Stop shuts down the slicelet.
	Stop() error
}

// SliceletConfig configures the server-side library.
type SliceletConfig struct {
	TargetName       string
	AssignerHost     string
	RPCPort          int    // default 24510
	PodIP            string // POD_IP env var by default
	PodUID           string // POD_UID env var by default
	Namespace        string // NAMESPACE env var by default
	Location         string // LOCATION env var by default
	WatchTimeout     time.Duration
	LoadFlushPeriod  time.Duration // default 1s
	LoadFlushBufSize int           // default 4096
}
