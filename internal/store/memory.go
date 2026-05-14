package store

import (
	"context"
	"sync"
	"time"

	"github.com/nilbot/dicer-go/pkg/dicer"
)

// Memory is an in-process Store. Mirrors upstream InMemoryStore.scala:
//   - All writes acquire generations in a loose [Incarnation].
//   - Writes succeed only when the supplied predecessor strictly
//     precedes the stored generation (OCC).
//   - Watch streams receive the current assignment immediately and
//     every subsequent update, coalesced to the latest value.
type Memory struct {
	mu          sync.Mutex
	incarnation dicer.Incarnation
	state       map[string]*targetState
	closed      bool
}

type targetState struct {
	mu          sync.Mutex
	current     *dicer.Assignment
	subscribers map[*memorySub]struct{}
}

type memorySub struct {
	ch     chan *dicer.Assignment
	cancel chan struct{}
}

// NewMemory creates a Memory store with a fresh loose incarnation
// (defaults to 1; the next-after-MIN loose value).
func NewMemory() *Memory {
	return &Memory{
		incarnation: dicer.MinIncarnation.NextLoose(),
		state:       make(map[string]*targetState),
	}
}

func (m *Memory) StoreIncarnation() dicer.Incarnation { return m.incarnation }

func (m *Memory) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil
	}
	m.closed = true
	for _, st := range m.state {
		st.mu.Lock()
		for sub := range st.subscribers {
			close(sub.cancel)
		}
		st.subscribers = nil
		st.mu.Unlock()
	}
	return nil
}

func (m *Memory) getOrCreate(target dicer.Target) *targetState {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := target.ParseableDescription()
	st, ok := m.state[key]
	if !ok {
		st = &targetState{subscribers: make(map[*memorySub]struct{})}
		m.state[key] = st
	}
	return st
}

func (m *Memory) Get(_ context.Context, target dicer.Target) (*dicer.Assignment, bool, error) {
	st := m.getOrCreate(target)
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.current == nil {
		return nil, false, nil
	}
	return st.current, true, nil
}

func (m *Memory) Write(_ context.Context, target dicer.Target, predecessor dicer.Generation, proposal *dicer.Assignment) (WriteResult, error) {
	st := m.getOrCreate(target)
	st.mu.Lock()
	defer st.mu.Unlock()
	existing := dicer.EmptyGeneration
	if st.current != nil {
		existing = st.current.Generation
	}
	if existing.Compare(predecessor) != 0 {
		gen := existing
		return WriteResult{OCCFailure: &gen}, nil
	}
	// We accept the proposal *generation* if it strictly succeeds the
	// existing one. Callers that prefer the store to allocate the
	// generation can use [NextGeneration] before constructing the
	// assignment.
	if proposal.Generation.Compare(existing) <= 0 {
		gen := existing
		return WriteResult{OCCFailure: &gen}, nil
	}
	st.current = proposal
	st.fanout()
	return WriteResult{Committed: proposal}, nil
}

// NextGeneration is a convenience that returns the generation an
// in-memory writer should label its next proposal with for target.
// Callers may also compute this themselves via NextGenerationForTime.
func (m *Memory) NextGeneration(target dicer.Target, now time.Time) dicer.Generation {
	st := m.getOrCreate(target)
	st.mu.Lock()
	defer st.mu.Unlock()
	prev := dicer.EmptyGeneration
	if st.current != nil {
		prev = st.current.Generation
	}
	return dicer.NextGenerationForTime(m.incarnation, now, prev)
}

func (m *Memory) Inform(_ context.Context, target dicer.Target, a *dicer.Assignment) error {
	st := m.getOrCreate(target)
	st.mu.Lock()
	defer st.mu.Unlock()
	if a.Generation.Incarnation != m.incarnation {
		// Cross-incarnation gossip is ignored upstream too.
		return nil
	}
	if st.current == nil || a.Generation.After(st.current.Generation) {
		st.current = a
		st.fanout()
	}
	return nil
}

func (m *Memory) Watch(ctx context.Context, target dicer.Target) (*Subscription, error) {
	st := m.getOrCreate(target)
	ch := make(chan *dicer.Assignment, 1)
	cancel := make(chan struct{})
	sub := &memorySub{ch: ch, cancel: cancel}
	st.mu.Lock()
	st.subscribers[sub] = struct{}{}
	if st.current != nil {
		select {
		case ch <- st.current:
		default:
		}
	}
	st.mu.Unlock()
	cancelFunc := func() {
		st.mu.Lock()
		if _, ok := st.subscribers[sub]; ok {
			delete(st.subscribers, sub)
			close(cancel)
		}
		st.mu.Unlock()
	}
	go func() {
		select {
		case <-ctx.Done():
			cancelFunc()
		case <-cancel:
		}
	}()
	return &Subscription{Updates: ch, Cancel: cancelFunc}, nil
}

// fanout publishes st.current to every subscriber. Coalescing: if a
// subscriber's buffer is full, the older pending value is overwritten
// — watchers only care about the latest assignment.
func (st *targetState) fanout() {
	a := st.current
	for sub := range st.subscribers {
		select {
		case sub.ch <- a:
		default:
			// Drain the stale value and try again — the watcher will
			// only ever observe the latest assignment.
			select {
			case <-sub.ch:
			default:
			}
			select {
			case sub.ch <- a:
			default:
			}
		}
	}
}
