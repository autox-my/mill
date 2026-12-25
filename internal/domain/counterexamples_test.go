//go:build counterexample

package domain_test

import (
	"strings"
	"testing"
	"time"

	"github.com/autox-my/mill/internal/domain"
)

// CE-DOM-01: ValidateSliceCreate permits creating a brand-new slice directly in terminal
// or active states (merged, ready_for_human, claimed without owner/lease), bypassing the
// lifecycle state machine and dependency/lease invariants.
func TestCounterexample_ValidateSliceCreateAllowsTerminalOrActiveInitialState(t *testing.T) {
	illegalInitialStates := []domain.SliceState{
		domain.StateClaimed,
		domain.StateGreen,
		domain.StateReadyForHuman,
		domain.StateMerged,
	}
	for _, st := range illegalInitialStates {
		err := domain.ValidateSliceCreate(domain.Slice{
			ID:    "S-CE-1",
			Repo:  "autox-my/mill",
			Title: "Bypass lifecycle on create",
			State: st,
		})
		if err == nil {
			t.Errorf("counterexample: ValidateSliceCreate accepted illegal initial state %q (expected ErrInvalidInput)", st)
		}
	}
}

// CE-DOM-02: ComputeFactoryPulse.Takeaway falsely labels a low-risk ready_for_human slice
// as "high-risk" whenever any OTHER open slice (e.g. an in-flight claimed slice) has high risk.
func TestCounterexample_ComputeFactoryPulseMisattributesHighRiskToLowRiskReadySlice(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	slices := []domain.Slice{
		{
			ID:        "S-LOW-READY",
			Repo:      "autox-my/mill",
			Title:     "Routine doc tweak",
			State:     domain.StateReadyForHuman,
			Risk:      domain.RiskLow,
			CreatedAt: now.Add(-2 * time.Hour),
			UpdatedAt: now.Add(-1 * time.Hour),
		},
		{
			ID:        "S-HIGH-INFLIGHT",
			Repo:      "autox-my/mill",
			Title:     "Risky migration still in flight",
			State:     domain.StateClaimed,
			Risk:      domain.RiskHigh,
			Owner:     "worker-1",
			CreatedAt: now.Add(-3 * time.Hour),
			UpdatedAt: now.Add(-30 * time.Minute),
		},
	}

	pulse := domain.ComputeFactoryPulse(slices, nil, now)
	if pulse.NextActionSliceID != "S-LOW-READY" {
		t.Fatalf("unexpected next action slice %q, want S-LOW-READY", pulse.NextActionSliceID)
	}
	if strings.Contains(strings.ToLower(pulse.Takeaway), "high-risk s-low-ready") {
		t.Errorf("counterexample: Takeaway misattributes high-risk to low-risk slice S-LOW-READY: %q", pulse.Takeaway)
	}
}

// CE-DOM-03: ComputeFactoryPulse.Merged7d checks only !UpdatedAt.Before(windowStart) with no
// upper bound against now, so future-dated merged slices inflate Merged7d while tallyRunPulse
// excludes future UTC days.
func TestCounterexample_ComputeFactoryPulseCountsFutureMergedSliceInMerged7d(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	future := now.AddDate(0, 0, 10)
	slices := []domain.Slice{
		{
			ID:        "S-FUTURE",
			Repo:      "autox-my/mill",
			Title:     "Clock-skewed future merge",
			State:     domain.StateMerged,
			CreatedAt: now,
			UpdatedAt: future,
		},
	}

	pulse := domain.ComputeFactoryPulse(slices, nil, now)
	if pulse.Merged7d != 0 {
		t.Errorf("counterexample: future-dated merged slice (UpdatedAt=%s > now=%s) counted in Merged7d=%d",
			future.Format(time.RFC3339), now.Format(time.RFC3339), pulse.Merged7d)
	}
}

// CE-DOM-04: DiagnoseSlice assumes runs are pre-sorted newest-first without checking CreatedAt,
// so passing chronological ascending runs (as returned by QueryRuns order=asc) causes
// LastFailurePhase to report the OLDEST failing phase instead of the LAST failing phase.
func TestCounterexample_DiagnoseSlicePicksOldestFailurePhaseWhenRunsAscending(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	sl := domain.Slice{
		ID:          "S-DIAG-1",
		Repo:        "autox-my/mill",
		Title:       "Ascending run order test",
		State:       domain.StateRed,
		LastVerdict: domain.VerdictRed,
	}
	ascRuns := []domain.RunEvent{
		{ID: 1, SliceID: "S-DIAG-1", Harness: "ci", Phase: "lint", Verdict: domain.VerdictRed, CreatedAt: now.Add(-2 * time.Hour)},
		{ID: 2, SliceID: "S-DIAG-1", Harness: "ci", Phase: "integration", Verdict: domain.VerdictRed, CreatedAt: now.Add(-5 * time.Minute)},
	}

	diag := domain.DiagnoseSlice(sl, ascRuns, now)
	if diag.LastFailurePhase != "integration" {
		t.Errorf("counterexample: DiagnoseSlice returned LastFailurePhase=%q on ascending runs, want most recent phase %q",
			diag.LastFailurePhase, "integration")
	}
}

// CE-DOM-05: DiagnoseSlice reports Stalled=true ("Gate failed") on an already-merged slice
// that recovered after an earlier historical RED run.
func TestCounterexample_DiagnoseSliceMarksMergedSliceAsStalledFromHistoricalRedRun(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	sl := domain.Slice{
		ID:          "S-MERGED-1",
		Repo:        "autox-my/mill",
		Title:       "Recovered and merged slice",
		State:       domain.StateMerged,
		LastVerdict: domain.VerdictGreen,
	}
	runs := []domain.RunEvent{
		{ID: 2, SliceID: "S-MERGED-1", Harness: "ci", Phase: "verify", Verdict: domain.VerdictGreen, CreatedAt: now.Add(-10 * time.Minute)},
		{ID: 1, SliceID: "S-MERGED-1", Harness: "ci", Phase: "verify", Verdict: domain.VerdictRed, CreatedAt: now.Add(-1 * time.Hour)},
	}

	diag := domain.DiagnoseSlice(sl, runs, now)
	if diag.Stalled {
		t.Errorf("counterexample: terminal merged GREEN slice reported Stalled=true (summary=%q)", diag.Summary)
	}
}
