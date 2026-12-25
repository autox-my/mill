package store_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/autox-my/mill/internal/domain"
	"github.com/autox-my/mill/internal/store"
)

func openVerifiedStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "verified.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestVerified_SingleStoreConcurrentClaimAndClaimNextNoDoubleClaim(t *testing.T) {
	st := openVerifiedStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

	// 1. Concurrent ClaimSlice on a single slice: exactly 1 winner.
	if err := st.CreateSlice(ctx, domain.Slice{ID: "S-RACE-1", Repo: "autox-my/mill", Title: "Race target"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	var winners []string
	start := make(chan struct{})
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			<-start
			owner := fmt.Sprintf("worker-%d", n)
			if _, err := st.ClaimSlice(ctx, "S-RACE-1", owner, 10*time.Minute, now); err == nil {
				mu.Lock()
				winners = append(winners, owner)
				mu.Unlock()
			}
		}(i)
	}
	close(start)
	wg.Wait()
	if len(winners) != 1 {
		t.Fatalf("expected exactly 1 ClaimSlice winner, got %d (%v)", len(winners), winners)
	}

	// 2. Concurrent ClaimNextSlice across 4 ready slices: 4 unique slices claimed, 0 double-claims.
	for i := 1; i <= 4; i++ {
		id := fmt.Sprintf("S-NEXT-%d", i)
		if err := st.CreateSlice(ctx, domain.Slice{ID: id, Repo: "autox-my/next", Title: id}); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
	}
	claimedBy := make(map[string]string)
	start2 := make(chan struct{})
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			<-start2
			owner := fmt.Sprintf("next-worker-%d", n)
			sl, err := st.ClaimNextSlice(ctx, "autox-my/next", owner, 10*time.Minute, now)
			if err == nil {
				mu.Lock()
				if prev, dup := claimedBy[sl.ID]; dup {
					t.Errorf("double-claim detected on %s: %s and %s", sl.ID, prev, owner)
				}
				claimedBy[sl.ID] = owner
				mu.Unlock()
			}
		}(i)
	}
	close(start2)
	wg.Wait()
	if len(claimedBy) != 4 {
		t.Fatalf("expected exactly 4 slices claimed via ClaimNextSlice, got %d", len(claimedBy))
	}
}

func TestVerified_ExpiredLeaseCannotBeRenewedAndTTLBoundariesRejected(t *testing.T) {
	st := openVerifiedStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

	if err := st.CreateSlice(ctx, domain.Slice{ID: "S-TTL", Repo: "autox-my/mill", Title: "TTL boundaries"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	for _, badTTL := range []time.Duration{0, -time.Second, -time.Hour} {
		if _, err := st.ClaimSlice(ctx, "S-TTL", "alice", badTTL, now); !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("ClaimSlice(ttl=%v): got %v, want ErrInvalidInput", badTTL, err)
		}
		if _, err := st.ClaimNextSlice(ctx, "autox-my/mill", "alice", badTTL, now); !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("ClaimNextSlice(ttl=%v): got %v, want ErrInvalidInput", badTTL, err)
		}
	}

	if _, err := st.ClaimSlice(ctx, "S-TTL", "alice", 5*time.Minute, now); err != nil {
		t.Fatalf("claim: %v", err)
	}
	// Exact expiry boundary (now == LeaseExpiresAt) and after expiry both fail renewal.
	for _, ts := range []time.Time{now.Add(5 * time.Minute), now.Add(6 * time.Minute)} {
		if _, err := st.RenewLease(ctx, "S-TTL", "alice", 5*time.Minute, ts); !errors.Is(err, domain.ErrNotLeaseOwner) {
			t.Errorf("RenewLease at %s: got %v, want ErrNotLeaseOwner", ts, err)
		}
	}
}

func TestVerified_ClaimRejectsDependenciesInNonMergedStates(t *testing.T) {
	st := openVerifiedStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

	if err := st.CreateSlice(ctx, domain.Slice{ID: "DEP-1", Repo: "autox-my/mill", Title: "Dep"}); err != nil {
		t.Fatalf("create dep: %v", err)
	}
	if err := st.CreateSlice(ctx, domain.Slice{ID: "CHILD-1", Repo: "autox-my/mill", Title: "Child", Needs: []string{"DEP-1"}}); err != nil {
		t.Fatalf("create child: %v", err)
	}

	assertBlocked := func(stage string) {
		t.Helper()
		if _, err := st.ClaimSlice(ctx, "CHILD-1", "w", 5*time.Minute, now); !errors.Is(err, domain.ErrDepsNotMet) {
			t.Fatalf("stage %s: ClaimSlice got %v, want ErrDepsNotMet", stage, err)
		}
	}

	assertBlocked("spec")
	_, _ = st.ClaimSlice(ctx, "DEP-1", "w", 5*time.Minute, now)
	_, _ = st.UpdateSliceState(ctx, "DEP-1", domain.StateRed, domain.VerdictRed, "", now)
	assertBlocked("red")
	_, _ = st.BlockSlice(ctx, "DEP-1", "w", "blocked", now)
	assertBlocked("blocked/ready_for_human")
	_, _ = st.UpdateSliceState(ctx, "DEP-1", domain.StateMerged, domain.VerdictGreen, "", now)

	if _, err := st.ClaimSlice(ctx, "CHILD-1", "w", 5*time.Minute, now); err != nil {
		t.Fatalf("expected CHILD-1 claim to succeed once DEP-1 merged, got %v", err)
	}
}

func TestVerified_ConcurrentRenewAndRecordRunUnderRace(t *testing.T) {
	st := openVerifiedStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

	if err := st.CreateSlice(ctx, domain.Slice{ID: "S-REC", Repo: "autox-my/mill", Title: "Concurrent runs"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := st.ClaimSlice(ctx, "S-REC", "alice", 10*time.Minute, now); err != nil {
		t.Fatalf("claim: %v", err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := st.RenewLease(ctx, "S-REC", "alice", 10*time.Minute, now.Add(time.Minute)); err != nil {
				t.Errorf("renew failed: %v", err)
			}
		}()
		go func(idx int) {
			defer wg.Done()
			if _, err := st.RecordRun(ctx, domain.RunEvent{
				SliceID: "S-REC", Harness: "ci", Phase: "verify", Verdict: domain.VerdictGreen, CreatedAt: now,
			}); err != nil {
				t.Errorf("record run %d failed: %v", idx, err)
			}
		}(i)
	}
	wg.Wait()

	runs, err := st.ListRuns(ctx, "S-REC", 50)
	if err != nil {
		t.Fatalf("list runs: %v", err)
	}
	if len(runs) != 8 {
		t.Fatalf("expected 8 runs, got %d", len(runs))
	}
}
