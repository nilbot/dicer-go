package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/nilbot/dicer-go/internal/store"
	"github.com/nilbot/dicer-go/pkg/dicer"
)

func mkAssignment(t *testing.T, gen dicer.Generation) *dicer.Assignment {
	t.Helper()
	addr, _ := dicer.NewResourceAddress("pod://p0")
	sq := dicer.NewSquid(addr, "p0-uid")
	e := dicer.SliceAssignment{
		Slice:      dicer.Full,
		Resources:  []dicer.Squid{sq},
		Generation: gen,
	}
	a, err := dicer.NewAssignment(gen, dicer.Affinity, false, []dicer.SliceAssignment{e})
	if err != nil {
		t.Fatalf("NewAssignment: %v", err)
	}
	return a
}

func TestMemory_WriteWatchInform(t *testing.T) {
	s := store.NewMemory()
	defer s.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	target, _ := dicer.NewTarget("demo")
	sub, err := s.Watch(ctx, target)
	if err != nil {
		t.Fatalf("Watch: %v", err)
	}
	defer sub.Cancel()

	gen := s.NextGeneration(target, time.Now())
	a1 := mkAssignment(t, gen)
	res, err := s.Write(ctx, target, dicer.EmptyGeneration, a1)
	if err != nil {
		t.Fatalf("Write: %v", err)
	}
	if res.Committed == nil {
		t.Fatalf("expected committed, got OCCFailure %v", res.OCCFailure)
	}

	select {
	case got := <-sub.Updates:
		if !got.Generation.Equal(gen) {
			t.Errorf("watch saw gen %v, want %v", got.Generation, gen)
		}
	case <-time.After(time.Second):
		t.Fatal("watch did not receive update")
	}

	// OCC failure when predecessor doesn't match.
	res2, err := s.Write(ctx, target, dicer.EmptyGeneration, mkAssignment(t, dicer.Generation{Incarnation: gen.Incarnation, Number: gen.Number + 1}))
	if err != nil {
		t.Fatalf("Write2: %v", err)
	}
	if res2.OCCFailure == nil {
		t.Fatal("expected OCC failure")
	}
}

func TestMemory_GetEmpty(t *testing.T) {
	s := store.NewMemory()
	defer s.Close()
	target, _ := dicer.NewTarget("demo")
	_, ok, err := s.Get(context.Background(), target)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if ok {
		t.Fatal("expected ok=false for empty store")
	}
}
