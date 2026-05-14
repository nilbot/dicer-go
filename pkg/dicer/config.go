package dicer

import (
	"fmt"
	"strings"
)

// ImbalanceTolerance enumerates the load-imbalance bands. Thresholds
// match upstream `target.proto`:
//
//	DEFAULT ≈ 10%   of max_load_hint
//	TIGHT   ≈ 2.5%  of max_load_hint
//	LOOSE   ≈ 40%   of max_load_hint
type ImbalanceTolerance uint8

const (
	ImbalanceDefault ImbalanceTolerance = iota
	ImbalanceTight
	ImbalanceLoose
)

// Ratio returns the imbalance tolerance as a fraction of max_load_hint.
func (t ImbalanceTolerance) Ratio() float64 {
	switch t {
	case ImbalanceTight:
		return 0.025
	case ImbalanceLoose:
		return 0.40
	default:
		return 0.10
	}
}

func (t ImbalanceTolerance) String() string {
	switch t {
	case ImbalanceTight:
		return "TIGHT"
	case ImbalanceLoose:
		return "LOOSE"
	default:
		return "DEFAULT"
	}
}

// ParseImbalanceTolerance accepts upstream's textual enum names.
func ParseImbalanceTolerance(s string) (ImbalanceTolerance, error) {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "", "DEFAULT":
		return ImbalanceDefault, nil
	case "TIGHT":
		return ImbalanceTight, nil
	case "LOOSE":
		return ImbalanceLoose, nil
	}
	return 0, fmt.Errorf("dicer: unknown ImbalanceToleranceHint %q", s)
}

// ReservationHint enumerates the uniform-reservation bands. Fractions
// match upstream `target.proto`:
//
//	NO_RESERVATION    ≈ 1%  (intentionally non-zero; see upstream notes)
//	SMALL_RESERVATION ≈ 10%
//	MEDIUM_RESERVATION≈ 20%
//	LARGE_RESERVATION ≈ 40%
type ReservationHint uint8

const (
	ReservationNone ReservationHint = iota
	ReservationSmall
	ReservationMedium
	ReservationLarge
)

// Fraction returns the reservation as a fraction of max_load_hint.
func (r ReservationHint) Fraction() float64 {
	switch r {
	case ReservationSmall:
		return 0.10
	case ReservationMedium:
		return 0.20
	case ReservationLarge:
		return 0.40
	default:
		// "NO_RESERVATION" is upstream-documented as a negligible 1%.
		return 0.01
	}
}

func (r ReservationHint) String() string {
	switch r {
	case ReservationSmall:
		return "SMALL_RESERVATION"
	case ReservationMedium:
		return "MEDIUM_RESERVATION"
	case ReservationLarge:
		return "LARGE_RESERVATION"
	default:
		return "NO_RESERVATION"
	}
}

// ParseReservationHint accepts upstream's textual enum names.
func ParseReservationHint(s string) (ReservationHint, error) {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "", "NO_RESERVATION", "MINIMAL_RESERVATION":
		return ReservationNone, nil
	case "SMALL_RESERVATION":
		return ReservationSmall, nil
	case "MEDIUM_RESERVATION":
		return ReservationMedium, nil
	case "LARGE_RESERVATION":
		return ReservationLarge, nil
	}
	return 0, fmt.Errorf("dicer: unknown ReservationHint %q", s)
}

// TargetConfig is the YAML representation of TargetConfigP from
// upstream `dicer/external/proto/target.proto`. Field tags follow the
// proto field names verbatim so the schemas are interchangeable to
// reviewers, even though wire-format is YAML not textproto.
type TargetConfig struct {
	OwnerTeamName string                 `yaml:"owner_team_name"`     // tag 5, required
	DefaultConfig TargetConfigFields     `yaml:"default_config"`      // tag 3, required
	Overrides     []TargetConfigOverride `yaml:"overrides,omitempty"` // tag 4
}

// TargetConfigFields carries the metric + replication knobs.
type TargetConfigFields struct {
	PrimaryRateMetric LoadBalancingMetric `yaml:"primary_rate_metric_config"`
	KeyReplication    *KeyReplication     `yaml:"key_replication_config,omitempty"`
}

// LoadBalancingMetric mirrors LoadBalancingMetricConfigP. MaxLoadHint
// is required; the hints default to DEFAULT / NO_RESERVATION.
type LoadBalancingMetric struct {
	MaxLoadHint                float64 `yaml:"max_load_hint"`
	ImbalanceToleranceHint     string  `yaml:"imbalance_tolerance_hint,omitempty"`
	UniformLoadReservationHint string  `yaml:"uniform_load_reservation_hint,omitempty"`
}

// KeyReplication mirrors KeyReplicationConfigP. When the field is omitted
// upstream defaults to single-replica.
type KeyReplication struct {
	MinReplicas int `yaml:"min_replicas"`
	MaxReplicas int `yaml:"max_replicas"`
}

// TargetConfigOverride applies override_config when the cluster matches
// any of the override_scopes.
type TargetConfigOverride struct {
	Scopes []ConfigScope      `yaml:"override_scopes"`
	Config TargetConfigFields `yaml:"override_config"`
}

// ConfigScope matches the LOCATION env var hierarchy:
// kubernetes-cluster:<env>/<cloud>/<domain>/<region>/<cluster-type>/<instance>.
// An empty field is a wildcard.
type ConfigScope struct {
	Env         string `yaml:"env,omitempty"`
	Cloud       string `yaml:"cloud,omitempty"`
	Domain      string `yaml:"domain,omitempty"`
	Region      string `yaml:"region,omitempty"`
	ClusterType string `yaml:"cluster_type,omitempty"`
	Instance    string `yaml:"instance,omitempty"`
}

// Validate returns nil iff the config is internally consistent.
func (c *TargetConfig) Validate() error {
	if c.OwnerTeamName == "" {
		return fmt.Errorf("dicer: owner_team_name is required")
	}
	if c.DefaultConfig.PrimaryRateMetric.MaxLoadHint <= 0 {
		return fmt.Errorf("dicer: default_config.primary_rate_metric_config.max_load_hint must be > 0")
	}
	if _, err := ParseImbalanceTolerance(c.DefaultConfig.PrimaryRateMetric.ImbalanceToleranceHint); err != nil {
		return err
	}
	if _, err := ParseReservationHint(c.DefaultConfig.PrimaryRateMetric.UniformLoadReservationHint); err != nil {
		return err
	}
	if kr := c.DefaultConfig.KeyReplication; kr != nil {
		if kr.MinReplicas < 1 {
			return fmt.Errorf("dicer: key_replication_config.min_replicas must be >= 1")
		}
		if kr.MaxReplicas < kr.MinReplicas {
			return fmt.Errorf("dicer: key_replication_config.max_replicas (%d) < min_replicas (%d)",
				kr.MaxReplicas, kr.MinReplicas)
		}
	}
	for i, ov := range c.Overrides {
		if ov.Config.PrimaryRateMetric.MaxLoadHint < 0 {
			return fmt.Errorf("dicer: override[%d].max_load_hint must be non-negative", i)
		}
	}
	return nil
}
