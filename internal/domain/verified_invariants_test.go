package domain_test

import (
	"math"
	"testing"
	"time"

	"github.com/autox-my/mill/internal/domain"
)

func TestVerified_DAGCycleAndMissingNeedsDetection(t *testing.T) {
	all := map[string]domain.Slice{
		"A": {ID: "A", Needs: []string{"B"}},
		"B": {ID: "B", Needs: []string{"C"}},
		"C": {ID: "C"},
	}

	if err := domain.ValidateNeeds("A", []string{"A"}, all); err == nil {
		t.Fatal("expected self-dependency A->A to fail")
	}
	if err := domain.ValidateNeeds("B", []string{"A"}, all); err == nil {
		t.Fatal("expected 2-node cycle A<->B to fail")
	}
	if err := domain.ValidateNeeds("C", []string{"A"}, all); err == nil {
		t.Fatal("expected 3-node cycle A->B->C->A to fail")
	}
	if err := domain.ValidateNeeds("C", []string{"NON-EXISTENT"}, all); err == nil {
		t.Fatal("expected missing dependency to fail")
	}
	if err := domain.ValidateNeeds("D", []string{"A", "C"}, all); err != nil {
		t.Fatalf("expected acyclic needs to succeed, got %v", err)
	}
}

func TestVerified_StateMachineRejectsIllegalTransitions(t *testing.T) {
	illegal := [][2]domain.SliceState{
		{domain.StateSpec, domain.StateMerged},
		{domain.StateSpec, domain.StateReadyForHuman},
		{domain.StateSpec, domain.StateGreen},
		{domain.StateLocked, domain.StateMerged},
		{domain.StateLocked, domain.StateGreen},
		{domain.StateClaimed, domain.StateReadyForHuman},
		{domain.StateClaimed, domain.StateMerged},
		{domain.StateRed, domain.StateReadyForHuman},
		{domain.StateRed, domain.StateMerged},
		{domain.StateReadyForHuman, domain.StateClaimed},
		{domain.StateReadyForHuman, domain.StateSpec},
	}
	for _, pair := range illegal {
		if domain.ValidTransition(pair[0], pair[1]) {
			t.Errorf("expected transition %s -> %s to be rejected", pair[0], pair[1])
		}
	}
	for _, target := range domain.ValidStates() {
		if domain.ValidTransition(domain.StateMerged, target) {
			t.Errorf("expected terminal merged -> %s to be rejected", target)
		}
	}
}

func TestVerified_FactoryPulseFreshnessExclusionAndWindowBoundaries(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	windowStart := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)

	emptyPulse := domain.ComputeFactoryPulse(nil, nil, now)
	if emptyPulse.CleanPassRate != nil || emptyPulse.Status != "idle" || len(emptyPulse.Heatmap7d) != 7 {
		t.Fatalf("unexpected empty pulse: %+v", emptyPulse)
	}

	slices := []domain.Slice{
		{ID: "F-1", Kind: domain.KindFreshness, State: domain.StateClaimed},
		{ID: "S-1", Kind: domain.KindFeature, State: domain.StateClaimed},
	}
	runs := []domain.RunEvent{
		{ID: 1, SliceID: "F-1", Phase: "verify", Verdict: domain.VerdictRed, CreatedAt: now},
		{ID: 2, SliceID: "S-1", Phase: "freshness", Verdict: domain.VerdictRed, CreatedAt: now},
		{ID: 3, SliceID: "S-1", Phase: "verify", Verdict: domain.VerdictGreen, DurationSec: 0, CreatedAt: windowStart},
		{ID: 4, SliceID: "S-1", Phase: "verify", Verdict: domain.VerdictRed, CreatedAt: windowStart.Add(-time.Nanosecond)},
		{ID: 5, SliceID: "S-1", Phase: "verify", Verdict: domain.VerdictRed, CreatedAt: now.AddDate(0, 0, 2)},
	}

	pulse := domain.ComputeFactoryPulse(slices, runs, now)
	if pulse.JudgedRuns7d != 1 || pulse.CleanGreenRuns7d != 1 || pulse.RedRuns7d != 0 {
		t.Fatalf("unexpected pulse counts: judged=%d clean=%d red=%d", pulse.JudgedRuns7d, pulse.CleanGreenRuns7d, pulse.RedRuns7d)
	}
	if pulse.CleanPassRate == nil || *pulse.CleanPassRate != 100 {
		t.Fatalf("expected CleanPassRate=100, got %v", pulse.CleanPassRate)
	}
}

func TestVerified_RunEventAndEvidenceValidationBoundaries(t *testing.T) {
	badCosts := []float64{-0.01, math.NaN(), math.Inf(1), math.Inf(-1)}
	for _, c := range badCosts {
		err := domain.ValidateRunEvent(domain.RunEvent{
			SliceID: "S-1", Harness: "ci", Phase: "verify", Verdict: domain.VerdictGreen, CostUSD: c,
		})
		if err == nil {
			t.Errorf("expected invalid cost %v to be rejected", c)
		}
	}

	for _, bad := range []string{"javascript:alert(1)", "DATA:text/html,x", "VbScript:msgbox(1)"} {
		if _, err := domain.ValidateEvidence([]string{bad}); err == nil {
			t.Errorf("expected unsafe evidence %q to be rejected", bad)
		}
	}

	tooMany := make([]string, domain.MaxEvidenceItems+1)
	for i := range tooMany {
		tooMany[i] = "https://example.com/e/" + string(rune('a'+i))
	}
	if _, err := domain.ValidateEvidence(tooMany); err == nil {
		t.Fatal("expected > MaxEvidenceItems to be rejected")
	}
}
