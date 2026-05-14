package assigner

import (
	"context"
	"errors"
	"time"

	"github.com/nilbot/dicer-go/internal/algorithm"
	"github.com/nilbot/dicer-go/pkg/dicer"
)

// Run starts the per-target generator loops and blocks until ctx is
// cancelled.
func (a *Assigner) Run(ctx context.Context) error {
	if len(a.targets) == 0 {
		// Nothing to do, but stay alive so ServeRPC continues serving.
		<-ctx.Done()
		return nil
	}
	errCh := make(chan error, len(a.targets))
	for name, ts := range a.targets {
		go func(name string, ts *targetState) {
			errCh <- a.runTarget(ctx, name, ts)
		}(name, ts)
	}
	var lastErr error
	completed := 0
	for completed < len(a.targets) {
		select {
		case err := <-errCh:
			completed++
			if err != nil && !errors.Is(err, context.Canceled) {
				lastErr = err
				a.logger.Error("target generator exited with error", "err", err)
			}
		case <-ctx.Done():
			return nil
		}
	}
	return lastErr
}

func (a *Assigner) runTarget(ctx context.Context, name string, ts *targetState) error {
	a.logger.Info("starting generator", "target", name)
	tick := time.NewTicker(a.opts.GenerationTick)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case now := <-tick.C:
			ts.pruneExpired(now, a.opts.HeartbeatTTL)
			if err := a.runOnce(ctx, name, ts); err != nil {
				a.logger.Error("generator tick failed", "target", name, "err", err)
			}
		}
	}
}

func (a *Assigner) runOnce(ctx context.Context, name string, ts *targetState) error {
	resources := ts.snapshotResources()
	if len(resources.Available) == 0 {
		// Without any heartbeats we can't generate an assignment.
		// Wait for the first slicelet to register.
		return nil
	}
	previous, _, err := a.store.Get(ctx, ts.loaded.Target)
	if err != nil {
		return err
	}
	loadMap := ts.aggregateLoad()
	now := time.Now()
	var predecessor dicer.Generation
	if previous != nil {
		predecessor = previous.Generation
	}
	gen := dicer.NextGenerationForTime(a.store.StoreIncarnation(), now, predecessor)

	start := time.Now()
	out, err := algorithm.Run(algorithm.Inputs{
		Target:     ts.loaded.Target,
		Config:     ts.loaded.Active,
		Resources:  resources,
		Previous:   previous,
		Load:       loadMap,
		Generation: gen,
	})
	a.metrics.GenerationLatency.Observe(time.Since(start).Seconds())
	if err != nil {
		return err
	}
	if out.Next == nil {
		return nil
	}
	if previous != nil && out.Next.Generation.Equal(previous.Generation) {
		// No change.
		return nil
	}
	res, err := a.store.Write(ctx, ts.loaded.Target, predecessor, out.Next)
	if err != nil {
		return err
	}
	if res.OCCFailure != nil {
		a.logger.Info("OCC failure; will retry next tick",
			"target", name, "current", res.OCCFailure)
		return nil
	}
	ts.markGenerated(out.Next)
	a.metrics.AssignerGenerations.Inc()
	a.metrics.AssignerKeysAdded.Add(float64(out.KeysAdded))
	a.metrics.AssignerKeysRemoved.Add(float64(out.KeysRemoved))
	a.metrics.AssignerSliceCount.Set(float64(len(out.Next.Entries())))
	a.logger.Info("published assignment",
		"target", name,
		"generation", out.Next.Generation.String(),
		"slices", len(out.Next.Entries()),
		"resources", len(resources.Available),
		"added", out.KeysAdded,
		"removed", out.KeysRemoved)
	return nil
}
