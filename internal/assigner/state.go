package assigner

import (
	"sync"
	"time"

	"github.com/nilbot/dicer-go/internal/algorithm"
	"github.com/nilbot/dicer-go/internal/config"
	"github.com/nilbot/dicer-go/pkg/dicer"
)

// targetState owns the per-target subscriber set and the latest load
// measurements. It is read/written from both the generator goroutine
// and HTTP handlers, so all accessors hold mu.
type targetState struct {
	loaded *config.Loaded

	mu       sync.Mutex
	healthy  map[dicer.Squid]time.Time
	previous map[dicer.Squid]bool            // resources present in the most recent assignment
	loads    map[squidKey]*algorithm.LoadMap // per-resource latest load
	lastTick time.Time
}

type squidKey struct {
	addr, uid string
}

func newTargetState(loaded *config.Loaded) *targetState {
	return &targetState{
		loaded:   loaded,
		healthy:  make(map[dicer.Squid]time.Time),
		previous: make(map[dicer.Squid]bool),
		loads:    make(map[squidKey]*algorithm.LoadMap),
	}
}

func (ts *targetState) recordHeartbeat(s dicer.Squid, healthy bool, now time.Time) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if healthy {
		ts.healthy[s] = now
	} else {
		delete(ts.healthy, s)
	}
}

// pruneExpired removes any heartbeats older than ttl.
func (ts *targetState) pruneExpired(now time.Time, ttl time.Duration) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	for s, t := range ts.healthy {
		if now.Sub(t) > ttl {
			delete(ts.healthy, s)
		}
	}
}

// snapshotResources returns the available + unhealthy set the algorithm
// should run on. Available = current heartbeats; unhealthy = present
// in the previous assignment but no longer heartbeating.
func (ts *targetState) snapshotResources() algorithm.Resources {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	available := make([]dicer.Squid, 0, len(ts.healthy))
	for s := range ts.healthy {
		available = append(available, s)
	}
	healthyMap := make(map[dicer.Squid]bool, len(ts.healthy))
	for s := range ts.healthy {
		healthyMap[s] = true
	}
	unhealthy := make([]dicer.Squid, 0)
	for s := range ts.previous {
		if !healthyMap[s] {
			unhealthy = append(unhealthy, s)
		}
	}
	return algorithm.Resources{Available: available, Unhealthy: unhealthy}
}

// recordLoad merges a slicelet's reported load into the per-target
// LoadMap. The simplest correct merge sums per-slice load across
// slicelets for the same slice; the upstream takes the maximum across
// replicas, but the algorithm only uses the sum.
func (ts *targetState) recordLoad(squid dicer.Squid, samples *algorithm.LoadMap) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	key := squidKey{squid.Address.URI, squid.UID}
	ts.loads[key] = samples
}

// aggregateLoad sums the most-recent report from each slicelet into
// one LoadMap. Slicelets reporting on slices the assigner doesn't
// recognise contribute nothing (the algorithm only consults loads on
// slices that already exist).
func (ts *targetState) aggregateLoad() algorithm.LoadMap {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	// Bucket-by-slice merge.
	bucket := map[string]*algorithm.LoadEntry{}
	for _, lm := range ts.loads {
		if lm == nil {
			continue
		}
		for _, e := range lm.Entries {
			key := e.Slice.String()
			if existing, ok := bucket[key]; ok {
				existing.Load += e.Load
			} else {
				cp := e
				bucket[key] = &cp
			}
		}
	}
	out := algorithm.LoadMap{Entries: make([]algorithm.LoadEntry, 0, len(bucket))}
	for _, e := range bucket {
		out.Entries = append(out.Entries, *e)
	}
	return out
}

func (ts *targetState) markGenerated(a *dicer.Assignment) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.previous = make(map[dicer.Squid]bool, len(a.AssignedResources()))
	for _, r := range a.AssignedResources() {
		ts.previous[r] = true
	}
}
