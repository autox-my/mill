//go:build counterexample

package webhooks_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/autox-my/mill/internal/domain"
	"github.com/autox-my/mill/internal/store"
	"github.com/autox-my/mill/internal/webhooks"
)

func signBody(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func newCounterexampleWebhookEnv(t *testing.T) (http.Handler, *store.Store, *webhooks.SQLiteDeliveryStore) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "wh.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ds, err := webhooks.OpenDeliveryStore(dbPath)
	if err != nil {
		t.Fatalf("open delivery store: %v", err)
	}
	t.Cleanup(func() { _ = ds.Close() })
	h := webhooks.NewHandler(webhooks.Config{
		Store:         st,
		Deliveries:    ds,
		ForgejoSecret: "forgejo-secret",
		PulseSecret:   "pulse-secret",
	})
	return h, st, ds
}

func postSignedForgejo(h http.Handler, event, deliveryID string, payload []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/webhooks/forgejo", bytes.NewReader(payload))
	req.Header.Set("X-Forgejo-Event", event)
	req.Header.Set("X-Forgejo-Delivery", deliveryID)
	req.Header.Set("X-Forgejo-Signature", signBody("forgejo-secret", payload))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// CE-WH-01: Cross-repo spoofing: a Forgejo PR-merged webhook from repo B ("attacker/repo-b")
// transitions a slice belonging to repo A ("autox-my/repo-a") to StateMerged without
// verifying repository ownership.
func TestCounterexample_CrossRepoSpoofingMergesForeignRepoSlice(t *testing.T) {
	h, st, _ := newCounterexampleWebhookEnv(t)
	ctx := context.Background()
	now := time.Now().UTC()

	if err := st.CreateSlice(ctx, domain.Slice{ID: "S-90", Repo: "autox-my/repo-a", Title: "Repo A slice"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	_, _ = st.ClaimSlice(ctx, "S-90", "alice", 10*time.Minute, now)
	_, _ = st.UpdateSliceState(ctx, "S-90", domain.StateGreen, domain.VerdictGreen, "", now)
	_, _ = st.UpdateSliceState(ctx, "S-90", domain.StateReadyForHuman, domain.VerdictGreen, "", now)

	payload := []byte(`{
		"action": "closed",
		"pull_request": {"number": 7, "title": "Spoof S-90", "merged": true, "head": {"ref": "feature/s-90-spoof"}},
		"repository": {"full_name": "attacker/repo-b", "name": "repo-b"}
	}`)
	rec := postSignedForgejo(h, "pull_request", "del-cross-repo-1", payload)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}

	got, err := st.GetSlice(ctx, "S-90")
	if err != nil {
		t.Fatalf("get slice: %v", err)
	}
	if got.State == domain.StateMerged {
		t.Errorf("counterexample: webhook from repository %q merged slice S-90 owned by %q",
			"attacker/repo-b", got.Repo)
	}
}

// CE-WH-02: advanceSliceToMerged force-marches spec, red, and explicitly blocked slices
// straight to merged with fabricated VerdictGreen, bypassing governance and human blockers.
func TestCounterexample_MergeWebhookForceMarchesSpecRedAndBlockedSlices(t *testing.T) {
	h, st, _ := newCounterexampleWebhookEnv(t)
	ctx := context.Background()
	now := time.Now().UTC()

	// 1. Blocked slice
	_ = st.CreateSlice(ctx, domain.Slice{ID: "S-91", Repo: "autox-my/mill", Title: "Blocked slice"})
	_, _ = st.ClaimSlice(ctx, "S-91", "alice", 10*time.Minute, now)
	_, _ = st.BlockSlice(ctx, "S-91", "alice", "CRITICAL BLOCKER: DO NOT MERGE", now)

	// 2. RED failing slice
	_ = st.CreateSlice(ctx, domain.Slice{ID: "S-92", Repo: "autox-my/mill", Title: "Failing RED slice"})
	_, _ = st.ClaimSlice(ctx, "S-92", "alice", 10*time.Minute, now)
	_, _ = st.UpdateSliceState(ctx, "S-92", domain.StateRed, domain.VerdictRed, "", now)

	// 3. Unclaimed spec slice
	_ = st.CreateSlice(ctx, domain.Slice{ID: "S-93", Repo: "autox-my/mill", Title: "Unclaimed spec slice"})

	for _, id := range []string{"S-91", "S-92", "S-93"} {
		payload := []byte(`{
			"action": "closed",
			"pull_request": {"number": 10, "title": "Merge ` + id + `", "merged": true, "head": {"ref": "feature/` + id + `"}},
			"repository": {"full_name": "autox-my/mill"}
		}`)
		postSignedForgejo(h, "pull_request", "del-bypass-"+id, payload)
		got, _ := st.GetSlice(ctx, id)
		if got.State == domain.StateMerged {
			t.Errorf("counterexample: merge webhook force-marched %s to merged (verdict=%s, block_reason=%q)",
				id, got.LastVerdict, got.BlockReason)
		}
	}
}

// CE-WH-03: Push webhook drops secondary slice IDs in multi-slice commit messages ("Merge S-10 and S-11")
// and extracts lowercase false-positives ("utf-8") instead of real slice IDs ("S-12").
func TestCounterexample_PushWebhookDropsSecondarySliceAndMatchesFalsePositive(t *testing.T) {
	h, st, _ := newCounterexampleWebhookEnv(t)
	ctx := context.Background()
	now := time.Now().UTC()

	for _, id := range []string{"S-10", "S-11", "S-12"} {
		_ = st.CreateSlice(ctx, domain.Slice{ID: id, Repo: "autox-my/mill", Title: id})
		_, _ = st.ClaimSlice(ctx, id, "alice", 10*time.Minute, now)
		_, _ = st.UpdateSliceState(ctx, id, domain.StateGreen, domain.VerdictGreen, "", now)
		_, _ = st.UpdateSliceState(ctx, id, domain.StateReadyForHuman, domain.VerdictGreen, "", now)
	}

	payload := []byte(`{
		"ref": "refs/heads/main",
		"repository": {"default_branch": "main", "full_name": "autox-my/mill"},
		"commits": [
			{"message": "Merge S-10 and S-11 into main"},
			{"message": "fix utf-8 decoding for S-12"}
		]
	}`)
	postSignedForgejo(h, "push", "del-multi-1", payload)

	s11, _ := st.GetSlice(ctx, "S-11")
	if s11.State != domain.StateMerged {
		t.Errorf("counterexample: secondary slice S-11 in commit message was silently dropped (state=%s)", s11.State)
	}
	s12, _ := st.GetSlice(ctx, "S-12")
	if s12.State != domain.StateMerged {
		t.Errorf("counterexample: slice S-12 was dropped because 'utf-8' matched first case-insensitively (state=%s)", s12.State)
	}
}

// CE-WH-04: Opening a PR from a normal non-slice branch ("fix/typo") causes ResolveSliceID("", "fix/typo")
// to return "fix/typo" instead of "", creating a garbage slice on the board.
func TestCounterexample_OpenedPRWithoutSliceIDCreatesGarbageSlice(t *testing.T) {
	h, st, _ := newCounterexampleWebhookEnv(t)

	payload := []byte(`{
		"action": "opened",
		"pull_request": {"number": 42, "title": "Fix README typo", "merged": false, "head": {"ref": "fix/typo"}},
		"repository": {"full_name": "autox-my/mill"}
	}`)
	postSignedForgejo(h, "pull_request", "del-open-non-slice", payload)

	slices, err := st.ListSlices(context.Background(), "")
	if err != nil {
		t.Fatalf("list slices: %v", err)
	}
	if len(slices) != 0 {
		t.Errorf("counterexample: non-slice PR branch %q created garbage slice ID=%q", "fix/typo", slices[0].ID)
	}
}

// CE-WH-05: webhook_deliveries keys on delivery_id globally instead of (source, delivery_id),
// so a Pulse delivery with the same delivery_id as a prior Forgejo delivery is silently dropped.
func TestCounterexample_DeliveryIDCollidesAcrossForgejoAndPulseSources(t *testing.T) {
	h, st, _ := newCounterexampleWebhookEnv(t)

	forgejoBody := []byte(`{"action":"labeled"}`)
	r1 := postSignedForgejo(h, "pull_request", "shared-delivery-42", forgejoBody)
	if r1.Code != http.StatusOK {
		t.Fatalf("forgejo status=%d", r1.Code)
	}

	pulseBody := []byte(`{"status":"firing","alert_id":"disk-full-1","title":"Root disk 98%","severity":"critical"}`)
	req := httptest.NewRequest(http.MethodPost, "/webhooks/pulse", bytes.NewReader(pulseBody))
	req.Header.Set("X-Pulse-Delivery", "shared-delivery-42")
	req.Header.Set("X-Pulse-Signature", signBody("pulse-secret", pulseBody))
	r2 := httptest.NewRecorder()
	h.ServeHTTP(r2, req)

	var resp map[string]string
	_ = json.Unmarshal(r2.Body.Bytes(), &resp)
	slices, _ := st.ListSlices(context.Background(), "")
	if resp["status"] == "duplicate" || len(slices) == 0 {
		t.Errorf("counterexample: Pulse alert with delivery_id=%q collided with Forgejo delivery and was dropped (resp=%v, slices=%d)",
			"shared-delivery-42", resp, len(slices))
	}
}

type flakyOnceStore struct {
	webhooks.SliceStore
	calls atomic.Int32
}

func (f *flakyOnceStore) GetSlice(ctx context.Context, id string) (domain.Slice, error) {
	if f.calls.Add(1) == 1 {
		return domain.Slice{}, errors.New("transient sqlite busy error")
	}
	return f.SliceStore.GetSlice(ctx, id)
}

// CE-WH-06: RecordDelivery commits delivery_id BEFORE processing the event, so a transient
// store failure returns 500 on attempt 1 and then permanently drops attempt 2's retry as "duplicate".
func TestCounterexample_PreProcessingDeliveryCommitPoisonsRetryAfterTransientError(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "flaky.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	ds, err := webhooks.OpenDeliveryStore(dbPath)
	if err != nil {
		t.Fatalf("open deliveries: %v", err)
	}
	defer ds.Close()

	ctx := context.Background()
	now := time.Now().UTC()
	_ = st.CreateSlice(ctx, domain.Slice{ID: "S-RETRY", Repo: "autox-my/mill", Title: "Retry test"})
	_, _ = st.ClaimSlice(ctx, "S-RETRY", "alice", 10*time.Minute, now)
	_, _ = st.UpdateSliceState(ctx, "S-RETRY", domain.StateGreen, domain.VerdictGreen, "", now)
	_, _ = st.UpdateSliceState(ctx, "S-RETRY", domain.StateReadyForHuman, domain.VerdictGreen, "", now)

	flaky := &flakyOnceStore{SliceStore: st}
	h := webhooks.NewHandler(webhooks.Config{
		Store:         flaky,
		Deliveries:    ds,
		ForgejoSecret: "forgejo-secret",
	})

	payload := []byte(`{
		"action": "closed",
		"pull_request": {"number": 5, "title": "Merge S-RETRY", "merged": true, "head": {"ref": "feature/s-retry"}},
		"repository": {"full_name": "autox-my/mill"}
	}`)

	r1 := postSignedForgejo(h, "pull_request", "del-flaky-1", payload)
	if r1.Code != http.StatusInternalServerError {
		t.Fatalf("expected transient 500 on attempt 1, got %d", r1.Code)
	}
	r2 := postSignedForgejo(h, "pull_request", "del-flaky-1", payload)
	got, _ := st.GetSlice(ctx, "S-RETRY")
	if got.State != domain.StateMerged {
		t.Errorf("counterexample: retry after transient 500 was poisoned as duplicate (resp=%s) and S-RETRY stayed %s",
			bytes.TrimSpace(r2.Body.Bytes()), got.State)
	}
}
