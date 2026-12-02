package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/autox-my/mill/internal/domain"
	"github.com/autox-my/mill/internal/store"
)

func TestStore_NeedsDAGAndClaimNext(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	ctx := context.Background()
	now := time.Now().UTC()

	if err := st.CreateSlice(ctx, domain.Slice{ID: "S-01", Repo: "org/a", Title: "Base"}); err != nil {
		t.Fatalf("create S-01: %v", err)
	}
	if err := st.CreateSlice(ctx, domain.Slice{ID: "S-02", Repo: "org/a", Title: "Dependent", Needs: []string{"S-01"}}); err != nil {
		t.Fatalf("create S-02: %v", err)
	}
	if err := st.CreateSlice(ctx, domain.Slice{ID: "S-03", Repo: "org/b", Title: "Other repo"}); err != nil {
		t.Fatalf("create S-03: %v", err)
	}

	// Claiming S-02 before S-01 is merged must fail with ErrDepsNotMet.
	if _, err := st.ClaimSlice(ctx, "S-02", "agent-1", 10*time.Minute, now); !errors.Is(err, domain.ErrDepsNotMet) {
		t.Fatalf("expected ErrDepsNotMet, got %v", err)
	}

	// Cycle check via SetSliceNeeds.
	if _, err := st.SetSliceNeeds(ctx, "S-01", []string{"S-02"}, now); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected cycle ErrInvalidInput, got %v", err)
	}

	// ClaimNextSlice for org/a must claim S-01 (skipping S-02 whose dep is unmet).
	claimed, err := st.ClaimNextSlice(ctx, "org/a", "agent-1", 10*time.Minute, now)
	if err != nil {
		t.Fatalf("claim next org/a: %v", err)
	}
	if claimed.ID != "S-01" {
		t.Fatalf("got claimed %s, want S-01", claimed.ID)
	}

	// No other ready slice in org/a right now.
	if _, err := st.ClaimNextSlice(ctx, "org/a", "agent-2", 10*time.Minute, now); !errors.Is(err, domain.ErrNoReadySlice) {
		t.Fatalf("expected ErrNoReadySlice, got %v", err)
	}

	// Merge S-01 -> S-02 becomes ready for ClaimNextSlice!
	if _, err := st.UpdateSliceState(ctx, "S-01", domain.StateGreen, domain.VerdictGreen, "", now); err != nil {
		t.Fatalf("green S-01: %v", err)
	}
	if _, err := st.UpdateSliceState(ctx, "S-01", domain.StateMerged, domain.VerdictGreen, "", now); err != nil {
		t.Fatalf("merge S-01: %v", err)
	}

	claimed2, err := st.ClaimNextSlice(ctx, "org/a", "agent-2", 10*time.Minute, now)
	if err != nil {
		t.Fatalf("claim next after merge: %v", err)
	}
	if claimed2.ID != "S-02" {
		t.Fatalf("got claimed %s, want S-02", claimed2.ID)
	}
}

func TestStore_BlockSliceAndEvidenceActor(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	ctx := context.Background()
	now := time.Now().UTC()

	if err := st.CreateSlice(ctx, domain.Slice{ID: "S-10", Repo: "org/a", Title: "Blockable"}); err != nil {
		t.Fatalf("create S-10: %v", err)
	}
	if _, err := st.ClaimSlice(ctx, "S-10", "codex via fd", 10*time.Minute, now); err != nil {
		t.Fatalf("claim: %v", err)
	}

	// Another owner cannot block an actively held lease.
	if _, err := st.BlockSlice(ctx, "S-10", "other", "nope", now); !errors.Is(err, domain.ErrNotLeaseOwner) {
		t.Fatalf("expected ErrNotLeaseOwner, got %v", err)
	}

	blocked, err := st.BlockSlice(ctx, "S-10", "codex via fd", "Need DNS approval", now)
	if err != nil {
		t.Fatalf("block slice: %v", err)
	}
	if blocked.State != domain.StateReadyForHuman || blocked.BlockReason != "Need DNS approval" || blocked.Owner != "" || blocked.LeaseExpiresAt != nil {
		t.Fatalf("unexpected blocked slice: %+v", blocked)
	}

	// Record run with Actor and Evidence.
	ev, err := st.RecordRun(ctx, domain.RunEvent{
		SliceID:  "S-10",
		Harness:  "codex",
		Actor:    "fd",
		Phase:    "verify",
		Verdict:  domain.VerdictGreen,
		Evidence: []string{"https://ci.example/runs/42", "artifacts/proof.png"},
	})
	if err != nil {
		t.Fatalf("record run: %v", err)
	}
	if ev.Actor != "fd" || len(ev.Evidence) != 2 {
		t.Fatalf("unexpected recorded run: %+v", ev)
	}

	runs, err := st.ListRuns(ctx, "S-10", 10)
	if err != nil || len(runs) != 1 || runs[0].Actor != "fd" || len(runs[0].Evidence) != 2 {
		t.Fatalf("unexpected listed runs: err=%v runs=%+v", err, runs)
	}
}
