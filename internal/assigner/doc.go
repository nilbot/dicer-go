// Package assigner is the Dicer control-plane.
//
// Components (mirroring upstream dicer/assigner/src):
//
//   - Server      — HTTP listener exposing /watch, /heartbeat, /load
//     per target.
//   - Generator   — per-target goroutine running the algorithm on
//     every tick (or on signal).
//   - Subscribers — manages the set of healthy resources for one
//     target, fed by Heartbeat.
//   - LoadAggregator — per-target LoadMap fed by Slicelet ReportLoad.
//
// The store fans assignments out to Watch streams; the Generator
// proposes new assignments to the store with OCC.
package assigner
