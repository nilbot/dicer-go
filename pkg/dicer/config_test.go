package dicer_test

import (
	"testing"

	"github.com/nilbot/dicer-go/pkg/dicer"
)

func TestImbalanceTolerance_Ratios(t *testing.T) {
	cases := map[dicer.ImbalanceTolerance]float64{
		dicer.ImbalanceDefault: 0.10,
		dicer.ImbalanceTight:   0.025,
		dicer.ImbalanceLoose:   0.40,
	}
	for tol, want := range cases {
		if got := tol.Ratio(); got != want {
			t.Errorf("%s.Ratio() = %v want %v", tol, got, want)
		}
	}
}

func TestReservationHint_Fractions(t *testing.T) {
	cases := map[dicer.ReservationHint]float64{
		dicer.ReservationNone:   0.01,
		dicer.ReservationSmall:  0.10,
		dicer.ReservationMedium: 0.20,
		dicer.ReservationLarge:  0.40,
	}
	for r, want := range cases {
		if got := r.Fraction(); got != want {
			t.Errorf("%s.Fraction() = %v want %v", r, got, want)
		}
	}
}

func TestTargetConfig_Validate(t *testing.T) {
	good := dicer.TargetConfig{
		OwnerTeamName: "t",
		DefaultConfig: dicer.TargetConfigFields{
			PrimaryRateMetric: dicer.LoadBalancingMetric{
				MaxLoadHint:            100.0,
				ImbalanceToleranceHint: "DEFAULT",
			},
		},
	}
	if err := good.Validate(); err != nil {
		t.Errorf("good config: %v", err)
	}

	bad := good
	bad.OwnerTeamName = ""
	if err := bad.Validate(); err == nil {
		t.Error("missing owner_team_name should fail")
	}

	bad = good
	bad.DefaultConfig.PrimaryRateMetric.MaxLoadHint = 0
	if err := bad.Validate(); err == nil {
		t.Error("zero max_load_hint should fail")
	}

	bad = good
	bad.DefaultConfig.PrimaryRateMetric.ImbalanceToleranceHint = "BOGUS"
	if err := bad.Validate(); err == nil {
		t.Error("bogus imbalance hint should fail")
	}
}
