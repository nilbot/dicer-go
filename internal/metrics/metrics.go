// Package metrics owns the Prometheus collectors for the Assigner and
// the client library. Metric names match the upstream Scala project's
// `dicer_assigner_*` / `dicer_client_*` prefixes so existing dashboards
// continue to work.
//
// All collectors are registered against a single [prometheus.Registry]
// that the assigner exposes on /metrics. Tests use [NewRegistry] to
// build an isolated collector set.
package metrics

import (
	"sync"
)

// Counter is a minimal counter abstraction so we can keep the metric
// surface stable without forcing every caller to depend on
// prometheus/client_golang directly. The default implementation is a
// no-op; wiring to Prometheus happens in [NewRegistry].
type Counter interface {
	Inc()
	Add(float64)
}

// Gauge is the corresponding gauge abstraction.
type Gauge interface {
	Set(float64)
	Add(float64)
	Inc()
	Dec()
}

// Histogram observes durations and load values.
type Histogram interface {
	Observe(float64)
}

// Registry bundles the metric set published by one assigner instance.
type Registry struct {
	AssignerGenerations Counter   // dicer_assigner_generations_total
	AssignerKeysAdded   Counter   // dicer_assigner_keys_added_total
	AssignerKeysRemoved Counter   // dicer_assigner_keys_removed_total
	AssignerActive      Gauge     // dicer_assigner_active_targets
	AssignerSliceCount  Gauge     // dicer_assigner_slice_count
	GenerationLatency   Histogram // dicer_assigner_generation_duration_seconds
	ClientLookups       Counter   // dicer_client_lookups_total
	ClientLookupMisses  Counter   // dicer_client_lookup_misses_total
	ClientWatchEvents   Counter   // dicer_client_watch_events_total
}

// NewRegistry returns a metric set backed by [prometheus.Registry] when
// usePrometheus is true and by in-memory counters otherwise. Tests use
// the in-memory implementation.
func NewRegistry(usePrometheus bool) *Registry {
	if usePrometheus {
		return newPromRegistry()
	}
	return newMemRegistry()
}

// --- in-memory implementation -------------------------------------------------

type memCounter struct {
	mu  sync.Mutex
	val float64
}

func (c *memCounter) Inc()          { c.Add(1) }
func (c *memCounter) Add(v float64) { c.mu.Lock(); c.val += v; c.mu.Unlock() }
func (c *memCounter) Get() float64  { c.mu.Lock(); v := c.val; c.mu.Unlock(); return v }

type memGauge struct {
	mu  sync.Mutex
	val float64
}

func (g *memGauge) Set(v float64) { g.mu.Lock(); g.val = v; g.mu.Unlock() }
func (g *memGauge) Add(v float64) { g.mu.Lock(); g.val += v; g.mu.Unlock() }
func (g *memGauge) Inc()          { g.Add(1) }
func (g *memGauge) Dec()          { g.Add(-1) }
func (g *memGauge) Get() float64  { g.mu.Lock(); v := g.val; g.mu.Unlock(); return v }

type memHistogram struct {
	mu      sync.Mutex
	samples []float64
}

func (h *memHistogram) Observe(v float64) {
	h.mu.Lock()
	h.samples = append(h.samples, v)
	h.mu.Unlock()
}
func (h *memHistogram) Samples() []float64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]float64(nil), h.samples...)
}

func newMemRegistry() *Registry {
	return &Registry{
		AssignerGenerations: &memCounter{},
		AssignerKeysAdded:   &memCounter{},
		AssignerKeysRemoved: &memCounter{},
		AssignerActive:      &memGauge{},
		AssignerSliceCount:  &memGauge{},
		GenerationLatency:   &memHistogram{},
		ClientLookups:       &memCounter{},
		ClientLookupMisses:  &memCounter{},
		ClientWatchEvents:   &memCounter{},
	}
}
