package webhooks_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/autox-my/mill/internal/domain"
)

func postForgejo(t *testing.T, h http.Handler, eventType, deliveryID string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/webhooks/forgejo", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forgejo-Event", eventType)
	req.Header.Set("X-Forgejo-Delivery", deliveryID)
	req.Header.Set("X-Forgejo-Signature", signHMAC("forgejo-secret", body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestForgejoActions_PostMergeFailureSurfacesRedAndFollowUpSlice(t *testing.T) {
	st, _, h := newTestEnv(t)
	ctx := context.Background()
	now := time.Now().UTC()

	// Seed a merged GREEN slice PP-12 (simulating local-merge push to main).
	if err := st.CreateSlice(ctx, domain.Slice{
		ID:          "PP-12",
		Repo:        "autox-my/pypals",
		Title:       "Sync pypals feed",
		State:       domain.StateMerged,
		LastVerdict: domain.VerdictGreen,
		Risk:        domain.RiskLow,
	}); err != nil {
		t.Fatalf("CreateSlice PP-12: %v", err)
	}

	payload := []byte(`{
		"action": "completed",
		"run": {
			"id": 3221,
			"title": "merge: PP-12 sync pypals feed",
			"prettyref": "main",
			"status": "failure",
			"html_url": "https://git.example.com/autox-my/pypals/actions/runs/3221"
		},
		"repository": {
			"full_name": "autox-my/pypals"
		}
	}`)

	rec := postForgejo(t, h, "action_run_failure", "deliv-ci-fail-1", payload)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp["status"] != "recorded" || resp["slice_id"] != "PP-12" {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if resp["followup_slice_id"] == "" {
		t.Fatalf("expected follow-up slice ID for post-merge CI failure, got %+v", resp)
	}

	// PP-12 should stay merged, flip last_verdict to RED, and have a recorded RED CI run.
	sl, err := st.GetSlice(ctx, "PP-12")
	if err != nil {
		t.Fatalf("GetSlice PP-12: %v", err)
	}
	if sl.State != domain.StateMerged || sl.LastVerdict != domain.VerdictRed {
		t.Fatalf("PP-12 want merged/RED, got %s/%s", sl.State, sl.LastVerdict)
	}
	runs, err := st.ListRuns(ctx, "PP-12", 10)
	if err != nil || len(runs) != 1 {
		t.Fatalf("expected 1 CI run for PP-12, got %d (err=%v)", len(runs), err)
	}
	if runs[0].Harness != "forgejo-actions" || runs[0].Phase != "ci" || runs[0].Verdict != domain.VerdictRed {
		t.Fatalf("unexpected run event: %+v", runs[0])
	}

	// Follow-up slice must be visible on the active board as spec/RED/high risk.
	follow, err := st.GetSlice(ctx, resp["followup_slice_id"])
	if err != nil {
		t.Fatalf("GetSlice follow-up: %v", err)
	}
	if follow.State != domain.StateSpec || follow.LastVerdict != domain.VerdictRed || follow.Risk != domain.RiskHigh {
		t.Fatalf("unexpected follow-up slice: %+v", follow)
	}
	if !strings.Contains(follow.Title, "PP-12") {
		t.Errorf("follow-up title %q should reference PP-12", follow.Title)
	}

	// Recovery event flips PP-12 back to GREEN and records a GREEN CI run.
	recoverPayload := []byte(`{
		"run": {
			"id": 3222,
			"title": "merge: PP-12 sync pypals feed",
			"prettyref": "main",
			"status": "success"
		},
		"repository": {
			"full_name": "autox-my/pypals"
		}
	}`)
	rec2 := postForgejo(t, h, "action_run_recover", "deliv-ci-rec-1", recoverPayload)
	if rec2.Code != http.StatusOK {
		t.Fatalf("recover expected 200, got %d: %s", rec2.Code, rec2.Body.String())
	}
	sl, _ = st.GetSlice(ctx, "PP-12")
	if sl.LastVerdict != domain.VerdictGreen {
		t.Fatalf("expected PP-12 verdict GREEN after recovery, got %s (at %v)", sl.LastVerdict, now)
	}
}

func TestForgejoActions_WorkflowRunAndStatusEvents(t *testing.T) {
	st, _, h := newTestEnv(t)
	ctx := context.Background()

	// Unmatched workflow_run failure on main -> auto-creates CI-* high-risk slice + records RED run.
	wfPayload := []byte(`{
		"action": "completed",
		"workflow_run": {
			"id": 9001,
			"display_title": "chore: update flake lock",
			"head_branch": "main",
			"conclusion": "failure",
			"html_url": "https://git.example.com/autox-my/mill/actions/runs/9001"
		},
		"repository": {
			"full_name": "autox-my/mill"
		}
	}`)
	rec := postForgejo(t, h, "workflow_run", "deliv-wf-fail-1", wfPayload)
	if rec.Code != http.StatusOK {
		t.Fatalf("workflow_run expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp["status"] != "created" || !strings.HasPrefix(resp["slice_id"], "CI-") {
		t.Fatalf("expected created CI-* slice for unmatched main failure, got %+v", resp)
	}
	runs, err := st.ListRuns(ctx, resp["slice_id"], 10)
	if err != nil || len(runs) != 1 || runs[0].Verdict != domain.VerdictRed {
		t.Fatalf("expected 1 RED run on auto-created CI slice, got %+v (err=%v)", runs, err)
	}

	// Commit status "pending" is ignored.
	pendingStatus := []byte(`{
		"state": "pending",
		"description": "CI running",
		"branches": [{"name": "feature/s-19-test"}],
		"repository": {"full_name": "autox-my/mill"}
	}`)
	recPending := postForgejo(t, h, "status", "deliv-status-pending-1", pendingStatus)
	if recPending.Code != http.StatusOK || !strings.Contains(recPending.Body.String(), `"ignored"`) {
		t.Fatalf("expected pending status to be ignored, got %d: %s", recPending.Code, recPending.Body.String())
	}

	// Commit status "failure" matching an existing open slice records RED run without follow-up slice.
	if err := st.CreateSlice(ctx, domain.Slice{
		ID:    "S-19",
		Repo:  "autox-my/mill",
		Title: "Open feature slice",
		State: domain.StateClaimed,
	}); err != nil {
		t.Fatalf("CreateSlice S-19: %v", err)
	}
	failStatus := []byte(`{
		"state": "failure",
		"description": "verify failed",
		"branches": [{"name": "feature/s-19-test"}],
		"repository": {"full_name": "autox-my/mill"}
	}`)
	recFail := postForgejo(t, h, "status", "deliv-status-fail-1", failStatus)
	if recFail.Code != http.StatusOK || !strings.Contains(recFail.Body.String(), `"recorded"`) {
		t.Fatalf("expected status failure to record run, got %d: %s", recFail.Code, recFail.Body.String())
	}
	sl19, _ := st.GetSlice(ctx, "S-19")
	if sl19.LastVerdict != domain.VerdictRed {
		t.Fatalf("expected S-19 last_verdict RED, got %s", sl19.LastVerdict)
	}
}

func TestForgejoPush_DefaultBranchAutoMergesSlices(t *testing.T) {
	st, _, h := newTestEnv(t)
	ctx := context.Background()

	if err := st.CreateSlice(ctx, domain.Slice{
		ID:    "S-06",
		Repo:  "autox-my/mill",
		Title: "Push-merged slice",
		State: domain.StateClaimed,
	}); err != nil {
		t.Fatalf("CreateSlice S-06: %v", err)
	}

	// Push to a feature branch must be ignored (not merged).
	featPush := []byte(`{
		"ref": "refs/heads/feature/s-06-ui",
		"commits": [{"message": "feat(webui): S-06 work in progress"}],
		"repository": {"default_branch": "main"}
	}`)
	recFeat := postForgejo(t, h, "push", "deliv-push-feat-1", featPush)
	if recFeat.Code != http.StatusOK || !strings.Contains(recFeat.Body.String(), `"ignored"`) {
		t.Fatalf("feature push got %d %s, want ignored", recFeat.Code, recFeat.Body.String())
	}

	// Push to refs/heads/main referencing S-06 advances it to merged.
	mainPush := []byte(`{
		"ref": "refs/heads/main",
		"head_commit": {"message": "feat(webui): S-06 anti-slop redesign"},
		"commits": [{"message": "feat(webui): S-06 anti-slop redesign"}],
		"repository": {"default_branch": "main"}
	}`)
	recMain := postForgejo(t, h, "push", "deliv-push-main-1", mainPush)
	if recMain.Code != http.StatusOK || !strings.Contains(recMain.Body.String(), `"merged"`) || !strings.Contains(recMain.Body.String(), `"S-06"`) {
		t.Fatalf("main push got %d %s, want merged S-06", recMain.Code, recMain.Body.String())
	}
	sl, err := st.GetSlice(ctx, "S-06")
	if err != nil || sl.State != domain.StateMerged || sl.LastVerdict != domain.VerdictGreen {
		t.Fatalf("expected S-06 merged GREEN, got err=%v sl=%+v", err, sl)
	}
}
