// Package dicerpb is a placeholder for future Protocol-Buffers / gRPC
// bindings.
//
// The initial port uses HTTP + NDJSON in [internal/wire] so the
// distribution does not require protoc, and so any platform with a Go
// toolchain can build the binaries with a single `go build ./...`.
// When/if a protobuf-on-wire variant is added, the generated code will
// land here and the [internal/wire] package will gain a protobuf
// codec alongside the JSON one.
package dicerpb
