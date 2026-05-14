// Package store persists assignments for the Assigner control plane.
//
// Two implementations are provided:
//
//   - [NewMemory] — non-durable, single-process. Generations are
//     allocated in a loose [Incarnation] (odd-valued). Suitable for
//     dev and tests. Faithful to upstream InMemoryStore.scala including
//     the OCC-on-Generation contract and the "informAssignment"
//     gossip path.
//
//   - [NewEtcd] — stubbed for v1. Returns ErrUnsupported on every
//     call so the caller can fall through to in-memory in development.
//
// Assignments are exchanged with watchers via a [WatchValueCell] that
// fans the latest published assignment out to a dynamic set of
// channel-based subscribers.
package store
