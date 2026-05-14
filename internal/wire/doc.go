// Package wire defines the on-the-wire message types and JSON encodings
// for Dicer's control-plane RPCs.
//
// The upstream Scala project uses a Databricks-internal RPC wrapper
// over Armeria gRPC; this port uses NDJSON over HTTP/1.1 chunked
// responses to stay protoc-free and portable. The framing of the
// upstream protocol — a server-streaming Watch RPC with generation
// tokens, plus point-to-point Heartbeat and ReportLoad — is preserved
// verbatim; only the byte format differs.
//
// All paths are stable and rooted at /v1/dicer:
//
//	GET  /v1/dicer/{target}/watch?since=<gen>
//	POST /v1/dicer/{target}/heartbeat
//	POST /v1/dicer/{target}/load
//
// The control plane (Assigner) hosts all three; Slicelets host the
// Watch endpoint only — Clerks fan out by reading from the nearest
// Slicelet.
package wire
