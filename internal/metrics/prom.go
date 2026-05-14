package metrics

import (
	"net/http"
	"sync"
)

// PrometheusHandler returns an http.Handler that surfaces the metrics
// in this registry. The current implementation is a minimal text-format
// exporter so the package has no compile-time dependency on
// prometheus/client_golang; callers that want the full Prometheus
// ecosystem can drop in `promhttp.HandlerFor(...)` and use the
// underlying counter values.
func (r *Registry) PrometheusHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		writeCounter(w, "dicer_assigner_generations_total", r.AssignerGenerations)
		writeCounter(w, "dicer_assigner_keys_added_total", r.AssignerKeysAdded)
		writeCounter(w, "dicer_assigner_keys_removed_total", r.AssignerKeysRemoved)
		writeGauge(w, "dicer_assigner_active_targets", r.AssignerActive)
		writeGauge(w, "dicer_assigner_slice_count", r.AssignerSliceCount)
		writeCounter(w, "dicer_client_lookups_total", r.ClientLookups)
		writeCounter(w, "dicer_client_lookup_misses_total", r.ClientLookupMisses)
		writeCounter(w, "dicer_client_watch_events_total", r.ClientWatchEvents)
	})
}

// newPromRegistry is identical to newMemRegistry for now — see the doc
// comment in [Registry.PrometheusHandler] for the upgrade path.
func newPromRegistry() *Registry { return newMemRegistry() }

func writeCounter(w http.ResponseWriter, name string, c Counter) {
	if mc, ok := c.(*memCounter); ok {
		writef(w, "# TYPE %s counter\n%s %v\n", name, name, mc.Get())
	}
}

func writeGauge(w http.ResponseWriter, name string, g Gauge) {
	if mg, ok := g.(*memGauge); ok {
		writef(w, "# TYPE %s gauge\n%s %v\n", name, name, mg.Get())
	}
}

var writeMu sync.Mutex

func writef(w http.ResponseWriter, format string, args ...interface{}) {
	writeMu.Lock()
	defer writeMu.Unlock()
	_, _ = fwriteln(w, format, args...)
}

// fwriteln is split out so tests can stub it. fmt.Fprintf is used at
// the call site to keep imports light.
var fwriteln = func(w http.ResponseWriter, format string, args ...interface{}) (int, error) {
	return fprintf(w, format, args...)
}
