package dicer

import (
	"fmt"
	"net/url"

	"github.com/nilbot/dicer-go/internal/rfc1123"
)

// Target identifies a Dicer-sharded service. The Name must conform to
// RFC 1123 label rules (≤63 chars, lowercase alphanumeric or '-', starts
// and ends with an alphanumeric). For multi-cluster deployments the
// optional Cluster URI disambiguates same-named targets.
type Target struct {
	Name    string
	Cluster string // optional Kubernetes cluster URI
}

// NewTarget validates and returns a Target.
func NewTarget(name string) (Target, error) {
	if err := rfc1123.Validate(name); err != nil {
		return Target{}, fmt.Errorf("dicer: target name: %w", err)
	}
	return Target{Name: name}, nil
}

// NewKubernetesTarget creates a Target scoped to a specific cluster URI.
func NewKubernetesTarget(cluster, name string) (Target, error) {
	if err := rfc1123.Validate(name); err != nil {
		return Target{}, fmt.Errorf("dicer: target name: %w", err)
	}
	if cluster != "" {
		if _, err := url.Parse(cluster); err != nil {
			return Target{}, fmt.Errorf("dicer: cluster URI: %w", err)
		}
	}
	return Target{Name: name, Cluster: cluster}, nil
}

// ParseableDescription is the canonical, parseable string form of a
// Target. Used as the storage key.
func (t Target) ParseableDescription() string {
	if t.Cluster != "" {
		return t.Cluster + ":" + t.Name
	}
	return t.Name
}

func (t Target) String() string { return t.ParseableDescription() }
