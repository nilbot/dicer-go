// Package dicer is the public API for the Dicer auto-sharder.
//
// Three concepts make up the public surface:
//
//   - [SliceKey] / [HighSliceKey] / [Slice]: byte-ordered keys and half-open
//     ranges over them. Conceptually equivalent to upstream
//     com.databricks.dicer.external.{SliceKey,Slice}; field names are
//     Go-idiomatic.
//
//   - [Assignment] / [Generation] / [Squid] / [SliceAssignment]: an immutable,
//     gap-free, non-overlapping cover of [Empty, Inf) mapping each slice to
//     one or more pod UIDs ("squids"), versioned by an
//     ([Incarnation], number) tuple.
//
//   - [Clerk] / [Slicelet]: client-side and server-side interfaces.
//     Concrete constructors are in github.com/nilbot/dicer-go/internal/client;
//     keep the import surface narrow so transports can be swapped without
//     ABI breaks for consumers of pkg/dicer.
//
// The wire protocol, control-plane internals, and the algorithm live under
// internal/. Importing them from outside the module is unsupported.
package dicer
