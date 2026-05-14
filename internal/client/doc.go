// Package client implements the Dicer client-side library: [dicer.Clerk]
// for routing requests to the right pod and [dicer.Slicelet] for the
// server-side counterpart that accepts assignments, fans them out to
// nearby Clerks, and accumulates per-key load measurements.
//
// Key design points:
//
//   - The hot-path lookup ([dicer.Clerk.SquidForKey]) reads an
//     immutable [dicer.Assignment] snapshot stored in
//     sync/atomic.Pointer — no locks, one binary search.
//   - The Slicelet's load accumulator is a single-consumer queue: per-
//     request handlers never block; a flush goroutine drains and
//     posts to the assigner periodically.
//   - The watch client transparently reconnects with exponential
//     backoff and resumes from the last seen generation.
package client
