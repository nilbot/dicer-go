package assigner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/nilbot/dicer-go/internal/algorithm"
	"github.com/nilbot/dicer-go/internal/config"
	"github.com/nilbot/dicer-go/internal/metrics"
	"github.com/nilbot/dicer-go/internal/store"
	"github.com/nilbot/dicer-go/internal/watch"
	"github.com/nilbot/dicer-go/internal/wire"
	"github.com/nilbot/dicer-go/pkg/dicer"
)

// Options bundles the assigner's dependencies.
type Options struct {
	// Store backs persistence and watch fan-out.
	Store store.Store
	// Targets maps target name to its resolved config.
	Targets map[string]*config.Loaded
	// Location is the assigner pod's LOCATION env value.
	Location string
	// Metrics is the metric registry; defaults to in-memory.
	Metrics *metrics.Registry
	// Logger is the slog handler; defaults to the global default.
	Logger *slog.Logger
	// GenerationTick is the cadence of the per-target generator loop.
	GenerationTick time.Duration
	// HeartbeatTTL is how long a heartbeat keeps a resource healthy.
	HeartbeatTTL time.Duration
}

// Assigner is the control-plane server.
type Assigner struct {
	opts    Options
	logger  *slog.Logger
	metrics *metrics.Registry
	store   store.Store
	mu      sync.Mutex
	targets map[string]*targetState
}

// New constructs an Assigner. The returned value is not yet running;
// call [Assigner.Run] and [Assigner.ServeRPC].
func New(opts Options) (*Assigner, error) {
	if opts.Store == nil {
		return nil, errors.New("assigner: Options.Store is required")
	}
	if opts.Metrics == nil {
		opts.Metrics = metrics.NewRegistry(false)
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.GenerationTick <= 0 {
		opts.GenerationTick = 2 * time.Second
	}
	if opts.HeartbeatTTL <= 0 {
		opts.HeartbeatTTL = 15 * time.Second
	}
	a := &Assigner{
		opts:    opts,
		logger:  opts.Logger,
		metrics: opts.Metrics,
		store:   opts.Store,
		targets: make(map[string]*targetState, len(opts.Targets)),
	}
	for name, loaded := range opts.Targets {
		a.targets[name] = newTargetState(loaded)
	}
	a.metrics.AssignerActive.Set(float64(len(a.targets)))
	return a, nil
}

// MetricsHandler returns the http.Handler serving /metrics.
func (a *Assigner) MetricsHandler() http.Handler { return a.metrics.PrometheusHandler() }

// ReadyzHandler is a minimal liveness/readiness probe.
func (a *Assigner) ReadyzHandler(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

// ServeRPC listens on port. The listener serves /watch, /heartbeat,
// and /load endpoints for every target.
func (a *Assigner) ServeRPC(ctx context.Context, port int) error {
	mux := http.NewServeMux()
	mux.Handle("/v1/dicer/", a.mux())
	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", port),
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	a.logger.Info("dicer-assigner serving RPC", "port", port)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Handler returns the http.Handler that serves all /v1/dicer/{target}/...
// endpoints (watch, heartbeat, load). Exposed for embedding in test
// harnesses where the assigner shares an httptest.Server with another
// component.
func (a *Assigner) Handler() http.Handler { return a.mux() }

// mux returns the http.Handler for all /v1/dicer/{target}/... paths.
func (a *Assigner) mux() http.Handler {
	watchH := watch.Handler(a.store)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Dispatch by suffix.
		switch {
		case endsWith(r.URL.Path, "/watch"):
			watchH.ServeHTTP(w, r)
		case endsWith(r.URL.Path, "/heartbeat"):
			a.handleHeartbeat(w, r)
		case endsWith(r.URL.Path, "/load"):
			a.handleLoad(w, r)
		default:
			http.NotFound(w, r)
		}
	})
}

func endsWith(s, suffix string) bool {
	return len(s) >= len(suffix) && s[len(s)-len(suffix):] == suffix
}

func (a *Assigner) handleHeartbeat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	target, ok := stripTarget(r.URL.Path, "/heartbeat")
	if !ok {
		http.Error(w, "bad path", http.StatusBadRequest)
		return
	}
	ts := a.target(target)
	if ts == nil {
		http.Error(w, "unknown target "+target, http.StatusNotFound)
		return
	}
	var hb wire.HeartbeatRequest
	if err := json.NewDecoder(r.Body).Decode(&hb); err != nil {
		http.Error(w, "bad body: "+err.Error(), http.StatusBadRequest)
		return
	}
	sq, err := wire.DecodeSquid(hb.Squid)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ts.recordHeartbeat(sq, hb.Healthy, time.Now())
	var latest dicer.Generation
	if cur, ok, _ := a.store.Get(r.Context(), ts.loaded.Target); ok {
		latest = cur.Generation
	}
	resp := wire.HeartbeatResponse{LatestGeneration: wire.EncodeGeneration(latest)}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func (a *Assigner) handleLoad(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	target, ok := stripTarget(r.URL.Path, "/load")
	if !ok {
		http.Error(w, "bad path", http.StatusBadRequest)
		return
	}
	ts := a.target(target)
	if ts == nil {
		http.Error(w, "unknown target "+target, http.StatusNotFound)
		return
	}
	var rep wire.LoadReport
	if err := json.NewDecoder(r.Body).Decode(&rep); err != nil {
		http.Error(w, "bad body: "+err.Error(), http.StatusBadRequest)
		return
	}
	sq, err := wire.DecodeSquid(rep.Squid)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	lm := algorithm.LoadMap{Entries: make([]algorithm.LoadEntry, 0, len(rep.Measures))}
	for _, sample := range rep.Measures {
		s, err := decodeSlice(sample.Low, sample.High)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		lm.Entries = append(lm.Entries, algorithm.LoadEntry{Slice: s, Load: sample.Load})
	}
	ts.recordLoad(sq, &lm)
	w.WriteHeader(http.StatusNoContent)
}

func decodeSlice(low, high string) (dicer.Slice, error) {
	lowKey := decodeKey(low)
	var hi dicer.HighSliceKey = dicer.Inf
	if high != "" {
		hi = decodeKey(high)
	}
	return dicer.NewSlice(lowKey, hi)
}

func decodeKey(s string) dicer.SliceKey {
	if s == "" {
		return dicer.Empty
	}
	b := make([]byte, len(s)/2)
	for i := 0; i < len(b); i++ {
		b[i] = (hexDigit(s[2*i]) << 4) | hexDigit(s[2*i+1])
	}
	return dicer.SliceKeyOf(b)
}

func hexDigit(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10
	}
	return 0
}

func stripTarget(path, tail string) (string, bool) {
	const prefix = "/v1/dicer/"
	if len(path) < len(prefix)+len(tail) {
		return "", false
	}
	if path[:len(prefix)] != prefix {
		return "", false
	}
	if path[len(path)-len(tail):] != tail {
		return "", false
	}
	return path[len(prefix) : len(path)-len(tail)], true
}

func (a *Assigner) target(name string) *targetState {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.targets[name]
}
