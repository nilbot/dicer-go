package dicer

import (
	"fmt"
	"net/url"
)

// ResourceAddress is a routable URI for a Dicer-managed resource (always
// a Kubernetes pod at present). Mirrors upstream ResourceAddress.scala.
type ResourceAddress struct {
	URI string
}

// NewResourceAddress validates and constructs a ResourceAddress.
func NewResourceAddress(uri string) (ResourceAddress, error) {
	if uri == "" {
		return ResourceAddress{}, fmt.Errorf("dicer: ResourceAddress URI must not be empty")
	}
	if _, err := url.Parse(uri); err != nil {
		return ResourceAddress{}, fmt.Errorf("dicer: ResourceAddress URI: %w", err)
	}
	return ResourceAddress{URI: uri}, nil
}

func (r ResourceAddress) String() string { return r.URI }

// Squid uniquely identifies an incarnation of a resource. It pairs a
// stable [ResourceAddress] (the pod's address, never reused across pods
// in steady state) with a UID that survives only as long as the pod
// incarnation. Upstream wraps this in a class; we keep the comparable
// struct shape that maps naturally to Go map keys and atomic snapshots.
type Squid struct {
	Address ResourceAddress
	UID     string
}

// NewSquid constructs a Squid; either field may be empty in tests.
func NewSquid(addr ResourceAddress, uid string) Squid {
	return Squid{Address: addr, UID: uid}
}

func (s Squid) String() string {
	if s.UID == "" {
		return s.Address.URI
	}
	return s.Address.URI + "#" + s.UID
}

// Equal reports whether two Squids refer to the same resource incarnation.
func (s Squid) Equal(o Squid) bool {
	return s.Address == o.Address && s.UID == o.UID
}
