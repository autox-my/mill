package domain_test

import (
	"strings"
	"testing"
	"time"

	"github.com/autox-my/mill/internal/domain"
)

func TestComputeFactoryPulse_HealthyReadyAndHeatmap(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	slices := []domain.Slice{
		{ID: "S-1", Repo: "org/repo", Title: "Merged this week", State: domain.StateMerged, Risk: domain.RiskLow, CreatedAt: now.Add(-48 * time.Hour), UpdatedAt: now.Add(-24 * time.Hour)},
		{ID: "S-2", Repo: "org/repo", Title: "Low risk ready", State: domain.StateReadyForHuman, Risk: domain.RiskLow, LastVerdict: domain.VerdictGreen, CreatedAt: now.Add(-12 * time.Hour), UpdatedAt: now.Add(-2 * time.Hour)},
		{ID: "S-3", Repo: "org/repo", Title: "High risk ready", State: domain.StateReadyForHuman, Risk: domain.RiskHigh, LastVerdict: domain.VerdictGreen, CreatedAt: now.Add(-6 * time.Hour), UpdatedAt: now.Add(-1 * time.Hour)},
		{ID: "S-4", Repo: "org/repo", Title: "In flight", State: domain.StateClaimed, Risk: domain.RiskLow, Owner: "agent", CreatedAt: now.Add(-1 * time.Hour), UpdatedAt: now.Add(-30 * time.Minute)},
	}
	runs := []domain.RunEvent{
		// Clean green today
		{ID: 1, SliceID: "S-2", Phase: "verify", Verdict: domain.VerdictGreen, CreatedAt: now.Add(-2 * time.Hour)},
		// Dirty green (has findings) today
		{ID: 2, SliceID: "S-3", Phase: "verify", Verdict: domain.VerdictGreen, FootprintFindings: 1, CreatedAt: now.Add(-1 * time.Hour)},
		// Clean green yesterday
		{ID: 3, SliceID: "S-1", Phase: "verify", Verdict: domain.VerdictGreen, CreatedAt: now.Add(-26 * time.Hour)},
		// Red run 2 days ago
		{ID: 4, SliceID: "S-3", Phase: "verify", Verdict: domain.VerdictRed, Amendments: 2, CreatedAt: now.Add(-50 * time.Hour)},
		// Old run outside 7d window (ignored)
		{ID: 5, SliceID: "S-1", Phase: "verify", Verdict: domain.VerdictRed, CreatedAt: now.Add(-10 * 24 * time.Hour)},
	}

	pulse := domain.ComputeFactoryPulse(slices, runs, now)
	if pulse.WindowDays != 7 {
		t.Fatalf("WindowDays = %d, want 7", pulse.WindowDays)
	}
	if pulse.JudgedRuns7d != 4 || pulse.CleanGreenRuns7d != 2 || pulse.RedRuns7d != 1 {
		t.Fatalf("unexpected 7d run counts: %+v", pulse)
	}
	if pulse.CleanPassRate == nil || *pulse.CleanPassRate != 50 {
		t.Fatalf("CleanPassRate = %v, want 50", pulse.CleanPassRate)
	}
	if pulse.Merged7d != 1 || pulse.ActiveInFlight != 1 || pulse.ReadyForHuman != 2 || pulse.HighRiskOpen != 1 {
		t.Fatalf("unexpected slice counts: %+v", pulse)
	}
	if pulse.NextActionSliceID != "S-3" {
		t.Fatalf("NextActionSliceID = %q, want S-3 (high-risk ready_for_human)", pulse.NextActionSliceID)
	}
	if pulse.Status != "degraded" {
		t.Fatalf("Status = %q, want degraded", pulse.Status)
	}
	if !strings.Contains(pulse.Takeaway, "S-3") {
		t.Fatalf("Takeaway should reference priority slice S-3, got %q", pulse.Takeaway)
	}
	if len(pulse.Heatmap7d) != 7 {
		t.Fatalf("len(Heatmap7d) = %d, want 7", len(pulse.Heatmap7d))
	}
	today := pulse.Heatmap7d[6]
	if today.Date != "2026-12-13" || today.Green != 2 || today.Findings != 1 || today.TopSliceID != "S-3" {
		t.Fatalf("unexpected today heatmap bucket: %+v", today)
	}
}

func TestComputeFactoryPulse_InboxZeroAndIdleStates(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)

	// Completely empty DB -> idle, nil CleanPassRate.
	idle := domain.ComputeFactoryPulse(nil, nil, now)
	if idle.Status != "idle" || idle.CleanPassRate != nil || idle.NextActionSliceID != "" {
		t.Fatalf("unexpected idle pulse: %+v", idle)
	}

	// All merged this week, 100% clean pass -> healthy Inbox Zero.
	slices := []domain.Slice{
		{ID: "S-10", Repo: "org/repo", Title: "Done", State: domain.StateMerged, CreatedAt: now.Add(-20 * time.Hour), UpdatedAt: now.Add(-5 * time.Hour)},
		{ID: "S-11", Repo: "org/repo", Title: "Done 2", State: domain.StateMerged, CreatedAt: now.Add(-10 * time.Hour), UpdatedAt: now.Add(-1 * time.Hour)},
	}
	runs := []domain.RunEvent{
		{ID: 1, SliceID: "S-10", Phase: "verify", Verdict: domain.VerdictGreen, CreatedAt: now.Add(-6 * time.Hour)},
		{ID: 2, SliceID: "S-11", Phase: "verify", Verdict: domain.VerdictGreen, CreatedAt: now.Add(-2 * time.Hour)},
	}
	healthy := domain.ComputeFactoryPulse(slices, runs, now)
	if healthy.Status != "healthy" || healthy.Merged7d != 2 || healthy.CleanPassRate == nil || *healthy.CleanPassRate != 100 {
		t.Fatalf("unexpected healthy pulse: %+v", healthy)
	}
	if !strings.Contains(strings.ToLower(healthy.Takeaway), "merged") {
		t.Fatalf("expected merged recap in takeaway, got %q", healthy.Takeaway)
	}
}

func TestComputeFactoryPulse_StalledOnRedOrExpired(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	expired := now.Add(-15 * time.Minute)
	slices := []domain.Slice{
		{ID: "S-RED", Repo: "org/repo", Title: "Failing gate", State: domain.StateRed, LastVerdict: domain.VerdictRed, Owner: "agent", LeaseExpiresAt: &expired, CreatedAt: now.Add(-2 * time.Hour)},
	}
	pulse := domain.ComputeFactoryPulse(slices, nil, now)
	if pulse.Status != "stalled" || pulse.NextActionSliceID != "S-RED" {
		t.Fatalf("expected stalled pulse pointing to S-RED, got %+v", pulse)
	}
}

func TestDiagnoseSlice_StalledAndClean(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	expired := now.Add(-10 * time.Minute)

	stalledSlice := domain.Slice{
		ID:             "S-50",
		Repo:           "org/repo",
		Title:          "Flaky test slice",
		State:          domain.StateRed,
		LastVerdict:    domain.VerdictRed,
		Owner:          "agent",
		LeaseExpiresAt: &expired,
		Attempt:        3,
		BlockReason:    "Waiting on schema approval",
	}
	runs := []domain.RunEvent{
		{ID: 1, SliceID: "S-50", Phase: "verify", Verdict: domain.VerdictRed, Amendments: 2, FootprintFindings: 1, CreatedAt: now.Add(-30 * time.Minute)},
		{ID: 2, SliceID: "S-50", Phase: "verify", Verdict: domain.VerdictRed, Amendments: 1, CreatedAt: now.Add(-15 * time.Minute)},
	}

	diag := domain.DiagnoseSlice(stalledSlice, runs, now)
	if !diag.Stalled || diag.SliceID != "S-50" {
		t.Fatalf("expected stalled diagnosis for S-50, got %+v", diag)
	}
	if diag.RedRuns != 2 || diag.TotalAmendments != 3 || diag.TotalFindings != 1 || diag.LastFailurePhase != "verify" {
		t.Fatalf("unexpected friction counts: %+v", diag)
	}
	if len(diag.Signals) < 4 || diag.Summary == "" || diag.SuggestedAction == "" {
		t.Fatalf("expected rich signals, summary, and suggested action, got %+v", diag)
	}

	cleanSlice := domain.Slice{
		ID:          "S-51",
		Repo:        "org/repo",
		Title:       "Clean green slice",
		State:       domain.StateReadyForHuman,
		LastVerdict: domain.VerdictGreen,
		Attempt:     1,
	}
	cleanDiag := domain.DiagnoseSlice(cleanSlice, []domain.RunEvent{
		{ID: 3, SliceID: "S-51", Phase: "verify", Verdict: domain.VerdictGreen, CreatedAt: now.Add(-5 * time.Minute)},
	}, now)
	if cleanDiag.Stalled || cleanDiag.RedRuns != 0 || cleanDiag.Summary == "" {
		t.Fatalf("expected non-stalled diagnosis for S-51, got %+v", cleanDiag)
	}
}

func TestSliceKind_ValidationAndPulseExclusion(t *testing.T) {
	if kind, err := domain.NormalizeKind(""); err != nil || kind != domain.KindFeature {
		t.Fatalf("NormalizeKind('') = (%q, %v), want feature", kind, err)
	}
	for _, valid := range []domain.SliceKind{domain.KindFeature, domain.KindFreshness, domain.KindMaintenance} {
		if !domain.ValidKind(valid) {
			t.Fatalf("ValidKind(%q) = false, want true", valid)
		}
		if got, err := domain.NormalizeKind(valid); err != nil || got != valid {
			t.Fatalf("NormalizeKind(%q) = (%q, %v)", valid, got, err)
		}
	}
	if _, err := domain.NormalizeKind("invalid-kind"); err == nil {
		t.Fatal("expected error for invalid kind")
	}
	if err := domain.ValidateSliceCreate(domain.Slice{ID: "FRESH-202612-mill", Repo: "org/mill", Title: "Audit", Kind: "bogus"}); err == nil {
		t.Fatal("expected ValidateSliceCreate to reject bogus kind")
	}

	// Freshness slices and phase="freshness" runs must NOT pollute feature Clean Pass Rate (7d).
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	slices := []domain.Slice{
		{ID: "S-1", Repo: "org/mill", Title: "Feature", Kind: domain.KindFeature, State: domain.StateMerged, CreatedAt: now.Add(-4 * time.Hour), UpdatedAt: now.Add(-1 * time.Hour)},
		{ID: "FRESH-202612-mill", Repo: "org/mill", Title: "Monthly audit", Kind: domain.KindFreshness, State: domain.StateReadyForHuman, CreatedAt: now.Add(-2 * time.Hour), UpdatedAt: now.Add(-1 * time.Hour)},
	}
	runs := []domain.RunEvent{
		{ID: 1, SliceID: "S-1", Phase: "verify", Verdict: domain.VerdictGreen, CreatedAt: now.Add(-2 * time.Hour)},
		{ID: 2, SliceID: "FRESH-202612-mill", Phase: "freshness", Verdict: domain.VerdictRed, FootprintFindings: 5, CreatedAt: now.Add(-1 * time.Hour)},
		{ID: 3, SliceID: "S-1", Phase: "freshness", Verdict: domain.VerdictRed, FootprintFindings: 3, CreatedAt: now.Add(-30 * time.Minute)},
	}
	pulse := domain.ComputeFactoryPulse(slices, runs, now)
	if pulse.JudgedRuns7d != 1 || pulse.CleanGreenRuns7d != 1 || pulse.RedRuns7d != 0 {
		t.Fatalf("freshness runs leaked into Clean Pass Rate counts: %+v", pulse)
	}
	if pulse.CleanPassRate == nil || *pulse.CleanPassRate != 100 {
		t.Fatalf("CleanPassRate = %v, want 100", pulse.CleanPassRate)
	}
}
