package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nilbot/dicer-go/internal/config"
)

func TestLoadDir_BasicAndOverride(t *testing.T) {
	dir := t.TempDir()
	yaml := `owner_team_name: caching
default_config:
  primary_rate_metric_config:
    max_load_hint: 100
    imbalance_tolerance_hint: DEFAULT
overrides:
  - override_scopes:
      - env: prod
        cloud: aws
    override_config:
      primary_rate_metric_config:
        max_load_hint: 500
        imbalance_tolerance_hint: TIGHT
`
	if err := os.WriteFile(filepath.Join(dir, "demo.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	// No matching scope.
	loaded, err := config.LoadDir(dir, "", "kubernetes-cluster:dev/local/public/local/dev/01")
	if err != nil {
		t.Fatalf("LoadDir: %v", err)
	}
	if loaded["demo"].Active.PrimaryRateMetric.MaxLoadHint != 100 {
		t.Errorf("default not used: %v", loaded["demo"].Active)
	}

	// Matching scope.
	loaded, err = config.LoadDir(dir, "", "kubernetes-cluster:prod/aws/public/us-east-1/k8s/01")
	if err != nil {
		t.Fatalf("LoadDir2: %v", err)
	}
	if loaded["demo"].Active.PrimaryRateMetric.MaxLoadHint != 500 {
		t.Errorf("override not applied: %v", loaded["demo"].Active)
	}
	if loaded["demo"].Active.PrimaryRateMetric.ImbalanceToleranceHint != "TIGHT" {
		t.Errorf("override hint not applied: %v", loaded["demo"].Active)
	}
}

func TestParseLocation(t *testing.T) {
	s, ok := config.ParseLocation("kubernetes-cluster:dev/aws/public/eu-west-1/k8s/03")
	if !ok {
		t.Fatal("ParseLocation returned ok=false")
	}
	if s.Env != "dev" || s.Cloud != "aws" || s.Region != "eu-west-1" || s.Instance != "03" {
		t.Errorf("scope mismatch: %+v", s)
	}
}
