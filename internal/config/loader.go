// Package config loads per-target TargetConfig YAML files and resolves
// overrides for the running pod's LOCATION.
//
// One file per target. The file's stem (basename minus .yaml) is the
// target name. This mirrors upstream's TargetConfigReader.scala
// which keys by file path.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/nilbot/dicer-go/pkg/dicer"
	yaml "gopkg.in/yaml.v3"
)

// Loaded is the resolved configuration for one target after override
// merging.
type Loaded struct {
	Target dicer.Target
	Raw    dicer.TargetConfig // before override resolution
	Active dicer.TargetConfigFields
}

// LoadDir walks dir, reads every *.yaml file as a [dicer.TargetConfig],
// validates, and returns the parsed configs keyed by target name.
// The advancedDir argument is reserved for parity with upstream's
// advanced-config overlay; nothing is read from it yet.
func LoadDir(dir, advancedDir string, location string) (map[string]*Loaded, error) {
	out := make(map[string]*Loaded)
	if dir == "" {
		return out, nil
	}
	scope, _ := ParseLocation(location)
	matches, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return nil, fmt.Errorf("config: glob %s: %w", dir, err)
	}
	for _, path := range matches {
		stem := strings.TrimSuffix(filepath.Base(path), ".yaml")
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("config: read %s: %w", path, err)
		}
		var cfg dicer.TargetConfig
		if err := yaml.Unmarshal(raw, &cfg); err != nil {
			return nil, fmt.Errorf("config: parse %s: %w", path, err)
		}
		if err := cfg.Validate(); err != nil {
			return nil, fmt.Errorf("config: validate %s: %w", path, err)
		}
		target, err := dicer.NewTarget(stem)
		if err != nil {
			return nil, fmt.Errorf("config: target name from %s: %w", path, err)
		}
		active := resolveOverrides(&cfg, scope)
		out[stem] = &Loaded{
			Target: target,
			Raw:    cfg,
			Active: active,
		}
	}
	if advancedDir != "" {
		// TODO: merge advanced overrides per upstream
		// dicer.assigner.config.advanced_target_config.proto.
	}
	return out, nil
}

// resolveOverrides applies the first matching override scope on top of
// DefaultConfig. The override semantics are "later fields win for
// scalars" per upstream merge_from rules.
func resolveOverrides(c *dicer.TargetConfig, scope dicer.ConfigScope) dicer.TargetConfigFields {
	active := c.DefaultConfig
	for _, ov := range c.Overrides {
		for _, s := range ov.Scopes {
			if matchesScope(s, scope) {
				mergeFields(&active, ov.Config)
				return active
			}
		}
	}
	return active
}

func matchesScope(pattern, actual dicer.ConfigScope) bool {
	return match(pattern.Env, actual.Env) &&
		match(pattern.Cloud, actual.Cloud) &&
		match(pattern.Domain, actual.Domain) &&
		match(pattern.Region, actual.Region) &&
		match(pattern.ClusterType, actual.ClusterType) &&
		match(pattern.Instance, actual.Instance)
}

func match(pattern, actual string) bool {
	if pattern == "" {
		return true
	}
	return pattern == actual
}

func mergeFields(into *dicer.TargetConfigFields, from dicer.TargetConfigFields) {
	if from.PrimaryRateMetric.MaxLoadHint != 0 {
		into.PrimaryRateMetric.MaxLoadHint = from.PrimaryRateMetric.MaxLoadHint
	}
	if from.PrimaryRateMetric.ImbalanceToleranceHint != "" {
		into.PrimaryRateMetric.ImbalanceToleranceHint = from.PrimaryRateMetric.ImbalanceToleranceHint
	}
	if from.PrimaryRateMetric.UniformLoadReservationHint != "" {
		into.PrimaryRateMetric.UniformLoadReservationHint = from.PrimaryRateMetric.UniformLoadReservationHint
	}
	if from.KeyReplication != nil {
		into.KeyReplication = from.KeyReplication
	}
}

// ParseLocation breaks a LOCATION env value of the form
// kubernetes-cluster:<env>/<cloud>/<domain>/<region>/<cluster-type>/<instance>
// into a [dicer.ConfigScope]. Returns the zero scope and false when the
// input does not match the expected shape.
func ParseLocation(s string) (dicer.ConfigScope, bool) {
	const prefix = "kubernetes-cluster:"
	if !strings.HasPrefix(s, prefix) {
		return dicer.ConfigScope{}, false
	}
	parts := strings.Split(s[len(prefix):], "/")
	scope := dicer.ConfigScope{}
	if len(parts) > 0 {
		scope.Env = parts[0]
	}
	if len(parts) > 1 {
		scope.Cloud = parts[1]
	}
	if len(parts) > 2 {
		scope.Domain = parts[2]
	}
	if len(parts) > 3 {
		scope.Region = parts[3]
	}
	if len(parts) > 4 {
		scope.ClusterType = parts[4]
	}
	if len(parts) > 5 {
		scope.Instance = parts[5]
	}
	return scope, true
}
