package client_test

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nilbot/dicer-go/internal/assigner"
	"github.com/nilbot/dicer-go/internal/client"
	"github.com/nilbot/dicer-go/internal/config"
	"github.com/nilbot/dicer-go/internal/metrics"
	"github.com/nilbot/dicer-go/internal/store"
	"github.com/nilbot/dicer-go/pkg/dicer"
)

// TestEndToEnd exercises the Assigner ↔ Slicelet ↔ Clerk loop in a
// single process. Spins up the assigner, registers one slicelet, waits
// for the clerk to learn the assignment, and verifies that the
// slicelet believes it owns the key the clerk routed to it.
func TestEndToEnd(t *testing.T) {
	t.Parallel()
	target := "demo"
	tgt, _ := dicer.NewTarget(target)
	loaded := map[string]*config.Loaded{
		target: {
			Target: tgt,
			Raw: dicer.TargetConfig{
				OwnerTeamName: "caching",
				DefaultConfig: dicer.TargetConfigFields{
					PrimaryRateMetric: dicer.LoadBalancingMetric{MaxLoadHint: 1000},
				},
			},
			Active: dicer.TargetConfigFields{
				PrimaryRateMetric: dicer.LoadBalancingMetric{MaxLoadHint: 1000},
			},
		},
	}

	mem := store.NewMemory()
	defer mem.Close()
	reg := metrics.NewRegistry(false)
	a, err := assigner.New(assigner.Options{
		Store:          mem,
		Targets:        loaded,
		Metrics:        reg,
		GenerationTick: 50 * time.Millisecond,
		HeartbeatTTL:   2 * time.Second,
	})
	if err != nil {
		t.Fatalf("assigner.New: %v", err)
	}

	srv := httptest.NewServer(a.Handler())
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	go a.Run(ctx)

	// Start a slicelet.
	slPort, err := freePort()
	if err != nil {
		t.Fatalf("freePort: %v", err)
	}
	sl, err := client.NewSlicelet(dicer.SliceletConfig{
		TargetName:      target,
		AssignerHost:    stripScheme(srv.URL),
		RPCPort:         slPort,
		PodIP:           "127.0.0.1",
		PodUID:          "uid-pod-0",
		LoadFlushPeriod: 100 * time.Millisecond,
	}, reg, nil)
	if err != nil {
		t.Fatalf("NewSlicelet: %v", err)
	}
	if err := sl.Start(ctx, slPort, nil); err != nil {
		t.Fatalf("slicelet Start: %v", err)
	}
	defer sl.Stop()

	// Clerk reads from the slicelet (with assigner fallback).
	clerk, err := client.NewClerk(dicer.ClerkConfig{
		TargetName:   target,
		SliceletHost: fmt.Sprintf("127.0.0.1:%d", slPort),
		AssignerHost: stripScheme(srv.URL),
	}, reg, nil)
	if err != nil {
		t.Fatalf("NewClerk: %v", err)
	}
	defer clerk.Close()

	if err := clerk.AwaitReady(ctx); err != nil {
		t.Fatalf("clerk AwaitReady: %v", err)
	}

	key := dicer.NewFingerprintBuilder().PutString("hello").Build()
	squid, ok := clerk.SquidForKey(ctx, key)
	if !ok {
		t.Fatal("clerk has no Squid for key")
	}
	if squid.UID != "uid-pod-0" {
		t.Errorf("unexpected squid: %v", squid)
	}

	// The slicelet should consider itself the owner of this key.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		h := sl.CreateHandle(key)
		if h.IsAssignedContinuously() {
			h.Close()
			return // success
		}
		h.Close()
		time.Sleep(50 * time.Millisecond)
	}
	t.Error("slicelet never claimed ownership of the key")
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	return port, nil
}

func stripScheme(u string) string {
	for _, p := range []string{"http://", "https://"} {
		if strings.HasPrefix(u, p) {
			return u[len(p):]
		}
	}
	return u
}

// keep net/http imported in case future tests need to dial endpoints
// directly.
var _ = http.MethodGet
