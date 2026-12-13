package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/autox-my/mill/internal/domain"
	"github.com/autox-my/mill/internal/httpapi"
	"github.com/autox-my/mill/internal/store"
)

func TestStatsPulse_AndSliceDiagnosisEndpoint(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	now := time.Now().UTC()
	if err := st.CreateSlice(ctx, domain.Slice{
		ID:        "S-DIAG",
		Repo:      "org/repo",
		Title:     "Stalled slice",
		CreatedAt: now.Add(-2 * time.Hour),
		UpdatedAt: now.Add(-2 * time.Hour),
	}); err != nil {
		t.Fatalf("CreateSlice: %v", err)
	}
	if _, err := st.ClaimSlice(ctx, "S-DIAG", "agent@mac", 30*time.Minute, now.Add(-1*time.Hour)); err != nil {
		t.Fatalf("ClaimSlice: %v", err)
	}
	if _, err := st.RecordRun(ctx, domain.RunEvent{
		SliceID:           "S-DIAG",
		Harness:           "verify",
		Phase:             "verify",
		Verdict:           domain.VerdictRed,
		Amendments:        2,
		FootprintFindings: 1,
		CreatedAt:         now.Add(-30 * time.Minute),
	}); err != nil {
		t.Fatalf("RecordRun: %v", err)
	}
	if _, err := st.UpdateSliceState(ctx, "S-DIAG", domain.StateRed, domain.VerdictRed, domain.RiskHigh, now.Add(-20*time.Minute)); err != nil {
		t.Fatalf("UpdateSliceState: %v", err)
	}

	h := httpapi.NewHandler(st, "test-secret")

	// 1. Unauthenticated diagnosis is rejected (401).
	unauthReq := httptest.NewRequest(http.MethodGet, "/slices/S-DIAG/diagnosis", nil)
	unauthRec := httptest.NewRecorder()
	h.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth diagnosis status = %d, want 401", unauthRec.Code)
	}

	// 2. Authenticated GET /slices/S-DIAG/diagnosis returns read-only stall diagnosis.
	diagReq := httptest.NewRequest(http.MethodGet, "/slices/S-DIAG/diagnosis", nil)
	diagReq.Header.Set("Authorization", "Bearer test-secret")
	diagRec := httptest.NewRecorder()
	h.ServeHTTP(diagRec, diagReq)
	if diagRec.Code != http.StatusOK {
		t.Fatalf("diagnosis status = %d body=%s", diagRec.Code, diagRec.Body.String())
	}
	var diag domain.SliceDiagnosis
	if err := json.Unmarshal(diagRec.Body.Bytes(), &diag); err != nil {
		t.Fatalf("unmarshal diagnosis: %v", err)
	}
	if !diag.Stalled || diag.RedRuns != 1 || diag.TotalAmendments != 2 || diag.TotalFindings != 1 || len(diag.Signals) == 0 {
		t.Fatalf("unexpected diagnosis payload: %+v", diag)
	}

	// 3. Missing slice returns 404.
	missReq := httptest.NewRequest(http.MethodGet, "/slices/NO-SUCH/diagnosis", nil)
	missReq.Header.Set("Authorization", "Bearer test-secret")
	missRec := httptest.NewRecorder()
	h.ServeHTTP(missRec, missReq)
	if missRec.Code != http.StatusNotFound {
		t.Fatalf("missing slice diagnosis status = %d, want 404", missRec.Code)
	}

	// 4. GET /stats includes single-source Pulse with 7-day heatmap and next_action_slice_id.
	statsReq := httptest.NewRequest(http.MethodGet, "/stats", nil)
	statsReq.Header.Set("Authorization", "Bearer test-secret")
	statsRec := httptest.NewRecorder()
	h.ServeHTTP(statsRec, statsReq)
	if statsRec.Code != http.StatusOK {
		t.Fatalf("stats status = %d body=%s", statsRec.Code, statsRec.Body.String())
	}
	var summary domain.StatsSummary
	if err := json.Unmarshal(statsRec.Body.Bytes(), &summary); err != nil {
		t.Fatalf("unmarshal stats: %v", err)
	}
	if summary.Pulse.WindowDays != 7 || len(summary.Pulse.Heatmap7d) != 7 || summary.Pulse.NextActionSliceID != "S-DIAG" || summary.Pulse.Status != "stalled" {
		t.Fatalf("unexpected stats pulse: %+v", summary.Pulse)
	}
}
