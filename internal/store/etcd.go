package store

import (
	"context"
	"fmt"

	"github.com/nilbot/dicer-go/pkg/dicer"
)

// Etcd is a stub for the durable, etcd-backed Store. The upstream
// EtcdPreferredAssignerStore implements a state machine over an etcd
// lease, a leader election, and a Watch stream. Porting it requires
// pulling in go.etcd.io/etcd/client/v3 and a sizeable amount of code
// that mirrors EtcdPreferredAssignerStore.scala (~430 lines) and
// EtcdBootstrapper.scala. Left as a follow-up.
//
// In the meantime, NewEtcd returns a wrapper around Memory so that
// running the assigner with --etcd=... still produces a working
// (non-HA) control plane.
type Etcd struct {
	endpoints []string
	*Memory
}

// NewEtcd dials endpoints and returns a Store. The current
// implementation is intentionally a wrapper around Memory; durability
// and leader election are TODO.
func NewEtcd(ctx context.Context, endpoints []string) (*Etcd, error) {
	if len(endpoints) == 0 {
		return nil, fmt.Errorf("store: at least one etcd endpoint is required")
	}
	return &Etcd{endpoints: endpoints, Memory: NewMemory()}, nil
}

func (e *Etcd) Endpoints() []string { return append([]string(nil), e.endpoints...) }

// Force the type to advertise that it implements Store.
var _ Store = (*Etcd)(nil)
var _ Store = (*Memory)(nil)

// avoid unused dicer import when type assertions get removed.
var _ = dicer.EmptyGeneration
