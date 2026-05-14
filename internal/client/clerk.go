package client

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nilbot/dicer-go/internal/metrics"
	"github.com/nilbot/dicer-go/internal/watch"
	"github.com/nilbot/dicer-go/pkg/dicer"
)

// Clerk is the concrete implementation of [dicer.Clerk]. It maintains
// an atomic.Pointer to the current [dicer.Assignment] for lock-free
// lookups, and runs a background goroutine consuming the watch stream
// from the local Slicelet (with the Assigner as fall-back).
type Clerk struct {
	cfg     dicer.ClerkConfig
	httpc   *http.Client
	logger  *slog.Logger
	metrics *metrics.Registry

	target  dicer.Target
	current atomic.Pointer[dicer.Assignment]

	readyCh chan struct{}
	readyMu sync.Mutex

	stopOnce sync.Once
	stop     chan struct{}
	wg       sync.WaitGroup

	// rrCounter is used to spread lookups across replicas in
	// round-robin order.
	rrCounter atomic.Uint64
}

// NewClerk constructs and starts a Clerk.
func NewClerk(cfg dicer.ClerkConfig, m *metrics.Registry, logger *slog.Logger) (*Clerk, error) {
	if cfg.TargetName == "" {
		return nil, errors.New("client: ClerkConfig.TargetName required")
	}
	if cfg.SliceletHost == "" && cfg.AssignerHost == "" {
		return nil, errors.New("client: ClerkConfig requires SliceletHost or AssignerHost")
	}
	if cfg.WatchTimeout == 0 {
		cfg.WatchTimeout = 30 * time.Second
	}
	if m == nil {
		m = metrics.NewRegistry(false)
	}
	if logger == nil {
		logger = slog.Default()
	}
	target, err := dicer.NewTarget(cfg.TargetName)
	if err != nil {
		return nil, err
	}
	c := &Clerk{
		cfg:     cfg,
		httpc:   &http.Client{Timeout: 0},
		logger:  logger,
		metrics: m,
		target:  target,
		readyCh: make(chan struct{}),
		stop:    make(chan struct{}),
	}
	c.wg.Add(1)
	go c.run()
	return c, nil
}

// AssignedSlices implements [dicer.Clerk].
func (c *Clerk) AssignedSlices() []dicer.SliceAssignment {
	a := c.current.Load()
	if a == nil {
		return nil
	}
	return a.Entries()
}

// SquidForKey implements [dicer.Clerk].
func (c *Clerk) SquidForKey(_ context.Context, k dicer.SliceKey) (dicer.Squid, bool) {
	c.metrics.ClientLookups.Inc()
	a := c.current.Load()
	if a == nil {
		c.metrics.ClientLookupMisses.Inc()
		return dicer.Squid{}, false
	}
	entry := a.LookUp(k)
	if len(entry.Resources) == 0 {
		c.metrics.ClientLookupMisses.Inc()
		return dicer.Squid{}, false
	}
	// Round-robin across replicas.
	idx := c.rrCounter.Add(1) % uint64(len(entry.Resources))
	return entry.Resources[idx], true
}

// AwaitReady implements [dicer.Clerk].
func (c *Clerk) AwaitReady(ctx context.Context) error {
	select {
	case <-c.readyCh:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-c.stop:
		return errors.New("client: clerk stopped")
	}
}

// Close implements [dicer.Clerk].
func (c *Clerk) Close() error {
	c.stopOnce.Do(func() { close(c.stop) })
	c.wg.Wait()
	return nil
}

func (c *Clerk) run() {
	defer c.wg.Done()
	hosts := []string{}
	if c.cfg.SliceletHost != "" {
		hosts = append(hosts, ensureScheme(c.cfg.SliceletHost))
	}
	if c.cfg.AssignerHost != "" {
		hosts = append(hosts, ensureScheme(c.cfg.AssignerHost))
	}
	if len(hosts) == 0 {
		return
	}
	idx := 0
	for {
		select {
		case <-c.stop:
			return
		default:
		}
		host := hosts[idx%len(hosts)]
		idx++
		ctx, cancel := context.WithCancel(context.Background())
		w := watch.New(c.httpc, host, c.target)
		w.OnError = func(err error) {
			c.logger.Warn("clerk watch error", "host", host, "err", err)
		}
		go w.Run(ctx)
	loop:
		for {
			select {
			case <-c.stop:
				w.Stop()
				cancel()
				return
			case a, ok := <-w.Updates():
				if !ok {
					break loop
				}
				c.current.Store(a)
				c.metrics.ClientWatchEvents.Inc()
				c.markReady()
			}
		}
		w.Stop()
		cancel()
		// brief pause before falling through to the next host
		select {
		case <-time.After(200 * time.Millisecond):
		case <-c.stop:
			return
		}
	}
}

func (c *Clerk) markReady() {
	c.readyMu.Lock()
	defer c.readyMu.Unlock()
	select {
	case <-c.readyCh:
		// already closed
	default:
		close(c.readyCh)
	}
}

func ensureScheme(h string) string {
	if len(h) >= 7 && h[:7] == "http://" {
		return h
	}
	if len(h) >= 8 && h[:8] == "https://" {
		return h
	}
	return fmt.Sprintf("http://%s", h)
}
