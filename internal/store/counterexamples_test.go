//go:build counterexample

package store_test

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/autox-my/mill/internal/domain"
	"github.com/autox-my/mill/internal/store"
)

func openCounterexampleStore(t *testing.T) (*store.Store, string) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "mill.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st, dbPath
}

// CE-STO-01: ClaimSlice succeeds on a terminal StateMerged slice, attaching a live lease
// and incrementing Attempt on already-merged work.
func TestCounterexample_ClaimSliceAllowsClaimingTerminalMergedSlice(t *testing.T) {
	st, _ := openCounterexampleStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

	if err := st.CreateSlice(ctx, domain.Slice{ID: "S-M1", Repo: "autox-my/mill", Title: "Merged slice"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := st.ClaimSlice(ctx, "S-M1", "alice", 10*time.Minute, now); err != nil {
		t.Fatalf("claim: %v", err)
	}
	if _, err := st.UpdateSliceState(ctx, "S-M1", domain.StateGreen, domain.VerdictGreen, "", now); err != nil {
		t.Fatalf("green: %v", err)
	}
	if _, err := st.UpdateSliceState(ctx, "S-M1", domain.StateMerged, domain.VerdictGreen, "", now); err != nil {
		t.Fatalf("merge: %v", err)
	}

	claimed, err := st.ClaimSlice(ctx, "S-M1", "bob", 10*time.Minute, now.Add(time.Minute))
	if err == nil {
		t.Errorf("counterexample: ClaimSlice succeeded on terminal merged slice S-M1 (owner=%q, lease=%v, attempt=%d)",
			claimed.Owner, claimed.LeaseExpiresAt, claimed.Attempt)
	}
}

// CE-STO-02: ClaimSlice on a blocked ready_for_human slice attaches an active lease onto
// state=ready_for_human (violating the ready_for_human lease-cleared invariant) while silently
// wiping BlockReason without moving the slice back to claimed.
func TestCounterexample_ClaimSliceOnReadyForHumanAttachesLeaseAndClearsBlocker(t *testing.T) {
	st, _ := openCounterexampleStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

	if err := st.CreateSlice(ctx, domain.Slice{ID: "S-RFH", Repo: "autox-my/mill", Title: "Blocked slice"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := st.ClaimSlice(ctx, "S-RFH", "alice", 10*time.Minute, now); err != nil {
		t.Fatalf("claim: %v", err)
	}
	if _, err := st.BlockSlice(ctx, "S-RFH", "alice", "needs human key", now); err != nil {
		t.Fatalf("block: %v", err)
	}

	claimed, err := st.ClaimSlice(ctx, "S-RFH", "bob", 10*time.Minute, now.Add(time.Minute))
	if err == nil && claimed.State == domain.StateReadyForHuman && claimed.LeaseExpiresAt != nil {
		t.Errorf("counterexample: ClaimSlice left slice in state=%q with live lease=%s and wiped block_reason=%q",
			claimed.State, claimed.LeaseExpiresAt.Format(time.RFC3339), claimed.BlockReason)
	}
}

// CE-STO-03: BlockSlice accepts empty owner ("") and skips hasActiveOtherLease, allowing any
// unattributed caller to evict an active unexpired lease held by another worker.
func TestCounterexample_BlockSliceWithEmptyOwnerEvictsActiveOtherLease(t *testing.T) {
	st, _ := openCounterexampleStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

	if err := st.CreateSlice(ctx, domain.Slice{ID: "S-BLK", Repo: "autox-my/mill", Title: "Actively leased slice"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := st.ClaimSlice(ctx, "S-BLK", "alice", 30*time.Minute, now); err != nil {
		t.Fatalf("claim: %v", err)
	}

	blocked, err := st.BlockSlice(ctx, "S-BLK", "", "unattributed eviction", now.Add(time.Minute))
	if err == nil {
		t.Errorf("counterexample: BlockSlice(owner=\"\") evicted alice's active lease (state=%s, owner=%q, reason=%q)",
			blocked.State, blocked.Owner, blocked.BlockReason)
	}
}

// CE-STO-04: UpdateSliceState does not check active lease validity, so an expired lease holder
// (after TTL has elapsed) can still advance a claimed slice to green and merged.
func TestCounterexample_ExpiredLeaseStillAllowsUpdateSliceState(t *testing.T) {
	st, _ := openCounterexampleStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

	if err := st.CreateSlice(ctx, domain.Slice{ID: "S-EXP", Repo: "autox-my/mill", Title: "Lease expiry test"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := st.ClaimSlice(ctx, "S-EXP", "alice", 1*time.Minute, now); err != nil {
		t.Fatalf("claim: %v", err)
	}

	afterExpiry := now.Add(10 * time.Minute)
	updated, err := st.UpdateSliceState(ctx, "S-EXP", domain.StateGreen, domain.VerdictGreen, "", afterExpiry)
	if err == nil {
		t.Errorf("counterexample: UpdateSliceState transitioned expired-lease slice S-EXP to %s at %s (expired at %s)",
			updated.State, afterExpiry.Format(time.RFC3339), updated.LeaseExpiresAt.Format(time.RFC3339))
	}
}

// CE-STO-05: Unblocking a blocked ready_for_human slice via UpdateSliceState (ready_for_human -> in_review)
// leaves the stale BlockReason intact on the slice.
func TestCounterexample_UnblockingViaUpdateSliceLeavesStaleBlockReason(t *testing.T) {
	st, _ := openCounterexampleStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

	if err := st.CreateSlice(ctx, domain.Slice{ID: "S-UNBLK", Repo: "autox-my/mill", Title: "Blocked then reviewed"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := st.ClaimSlice(ctx, "S-UNBLK", "alice", 10*time.Minute, now); err != nil {
		t.Fatalf("claim: %v", err)
	}
	if _, err := st.BlockSlice(ctx, "S-UNBLK", "alice", "awaiting decision", now); err != nil {
		t.Fatalf("block: %v", err)
	}

	resumed, err := st.UpdateSliceState(ctx, "S-UNBLK", domain.StateInReview, "", "", now.Add(time.Minute))
	if err != nil {
		t.Fatalf("update ready_for_human -> in_review: %v", err)
	}
	if resumed.BlockReason != "" {
		t.Errorf("counterexample: slice transitioned ready_for_human -> in_review still carries stale block_reason=%q",
			resumed.BlockReason)
	}
}

// CE-STO-06: UpdateSliceState allows transitioning a slice to merged even when its DAG
// dependencies (needs) are still unmerged (spec/red), and SetSliceNeeds allows adding
// unmerged needs to an already-claimed or already-merged slice.
func TestCounterexample_UpdateSliceStateToMergedIgnoresUnmetNeeds(t *testing.T) {
	st, _ := openCounterexampleStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

	if err := st.CreateSlice(ctx, domain.Slice{ID: "S-DEP", Repo: "autox-my/mill", Title: "Unmerged prerequisite"}); err != nil {
		t.Fatalf("create dep: %v", err)
	}
	if err := st.CreateSlice(ctx, domain.Slice{ID: "S-CHILD", Repo: "autox-my/mill", Title: "Dependent slice"}); err != nil {
		t.Fatalf("create child: %v", err)
	}
	if _, err := st.ClaimSlice(ctx, "S-CHILD", "alice", 10*time.Minute, now); err != nil {
		t.Fatalf("claim child: %v", err)
	}
	if _, err := st.SetSliceNeeds(ctx, "S-CHILD", []string{"S-DEP"}, now); err != nil {
		t.Fatalf("set needs on claimed child: %v", err)
	}
	if _, err := st.UpdateSliceState(ctx, "S-CHILD", domain.StateGreen, domain.VerdictGreen, "", now); err != nil {
		t.Fatalf("green child: %v", err)
	}
	merged, err := st.UpdateSliceState(ctx, "S-CHILD", domain.StateMerged, domain.VerdictGreen, "", now)
	if err == nil {
		t.Errorf("counterexample: S-CHILD transitioned to %s while prerequisite S-DEP is still in state spec", merged.State)
	}
}

// CE-STO-07: CreateSlice validates TrimSpace(ID) != "" but stores raw untrimmed IDs,
// allowing lookalike duplicates ("S-TRIM" and " S-TRIM ") to coexist on the board.
func TestCounterexample_CreateSliceDoesNotTrimIDWhitespace(t *testing.T) {
	st, _ := openCounterexampleStore(t)
	ctx := context.Background()

	if err := st.CreateSlice(ctx, domain.Slice{ID: "S-TRIM", Repo: "autox-my/mill", Title: "Canonical"}); err != nil {
		t.Fatalf("create canonical: %v", err)
	}
	err := st.CreateSlice(ctx, domain.Slice{ID: " S-TRIM ", Repo: "autox-my/mill", Title: "Whitespace lookalike"})
	if err == nil {
		t.Errorf("counterexample: CreateSlice allowed untrimmed duplicate ID %q alongside %q", " S-TRIM ", "S-TRIM")
	}
}

// CE-STO-08: Multiple independent Store handles on the same SQLite WAL file (e.g. mill serve
// + local CLI worker) use BEGIN DEFERRED transactions; concurrent read-then-write upgrades in
// ClaimNextSlice trigger SQLITE_BUSY errors despite PRAGMA busy_timeout=5000.
func TestCounterexample_MultiHandleConcurrentSQLiteClaimNextHitsSQLiteBusy(t *testing.T) {
	st0, dbPath := openCounterexampleStore(t)
	ctx := context.Background()
	const workers = 6
	const numSlices = 24
	for i := 0; i < numSlices; i++ {
		id := "S-CONC-" + string(rune('A'+i))
		if err := st0.CreateSlice(ctx, domain.Slice{ID: id, Repo: "autox-my/mill", Title: "Concurrent work"}); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
	}

	stores := make([]*store.Store, workers)
	for i := 0; i < workers; i++ {
		s, err := store.Open(dbPath)
		if err != nil {
			t.Fatalf("open handle %d: %v", i, err)
		}
		defer s.Close()
		stores[i] = s
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	var busyErrs []error

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int, s *store.Store) {
			defer wg.Done()
			<-start
			owner := "worker-" + string(rune('0'+idx))
			for j := 0; j < 4; j++ {
				_, err := s.ClaimNextSlice(ctx, "autox-my/mill", owner, 5*time.Minute, time.Now().UTC())
				if err != nil && strings.Contains(strings.ToUpper(err.Error()), "BUSY") || (err != nil && strings.Contains(strings.ToLower(err.Error()), "locked")) {
					mu.Lock()
					busyErrs = append(busyErrs, err)
					mu.Unlock()
				}
			}
		}(i, stores[i])
	}
	close(start)
	wg.Wait()

	if len(busyErrs) > 0 {
		t.Errorf("counterexample: multi-handle SQLite ClaimNextSlice hit %d SQLITE_BUSY/locked errors under BEGIN DEFERRED (first: %v)",
			len(busyErrs), busyErrs[0])
	}
}
