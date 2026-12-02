package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/autox-my/mill/internal/domain"
	"github.com/autox-my/mill/internal/store"
)

func TestCLI_NeedsClaimNextRunBlockAndWait(t *testing.T) {
	t.Setenv("MILL_URL", "")
	t.Setenv("MILL_PROFILE", "")
	db := filepath.Join(t.TempDir(), "mill.db")

	mustRun := func(args ...string) string {
		t.Helper()
		var out, errBuf bytes.Buffer
		full := append([]string{"--db", db}, args...)
		code := run(full, &out, &errBuf)
		if code != 0 {
			t.Fatalf("mill %v exited %d: stdout=%q stderr=%q", args, code, out.String(), errBuf.String())
		}
		return out.String()
	}

	mustRun("slice", "create", "--id", "S-1", "--repo", "org/a", "--title", "Base")
	mustRun("slice", "create", "--id", "S-2", "--repo", "org/a", "--title", "Child", "--needs", "S-1")

	// mill slice run on S-1 (exit 0) -> records GREEN run with actor + evidence, moves slice to green.
	out := mustRun("slice", "run", "--id", "S-1", "--as", "codex", "--owner", "fd", "--evidence", "https://ci.example/1", "--", "sh", "-c", "echo verified")
	if !strings.Contains(out, "verified") {
		t.Fatalf("expected child stdout, got %q", out)
	}

	st, err := store.Open(db)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer st.Close()

	s1, err := st.GetSlice(context.Background(), "S-1")
	if err != nil || s1.State != domain.StateGreen || s1.Owner != "codex via fd" {
		t.Fatalf("unexpected S-1 after run: err=%v sl=%+v", err, s1)
	}
	runs, err := st.ListRuns(context.Background(), "S-1", 5)
	if err != nil || len(runs) != 1 || runs[0].Verdict != domain.VerdictGreen || runs[0].Actor != "fd" || len(runs[0].Evidence) != 1 {
		t.Fatalf("unexpected S-1 runs: err=%v runs=%+v", err, runs)
	}

	// Merge S-1 so S-2 becomes claimable via --next.
	mustRun("slice", "update", "--id", "S-1", "--state", "merged", "--verdict", "GREEN")

	// Failing command on --next propagates exit code 7 and marks S-2 red.
	var failOut, failErr bytes.Buffer
	code := run([]string{"--db", db, "slice", "run", "--next", "--repo", "org/a", "--as", "codex", "--owner", "fd", "--", "sh", "-c", "exit 7"}, &failOut, &failErr)
	if code != 7 {
		t.Fatalf("expected child exit code 7, got %d (stderr=%q)", code, failErr.String())
	}

	// Block S-2 for human review.
	mustRun("slice", "block", "--id", "S-2", "--as", "codex", "--owner", "fd", "--reason", "Need DNS approval")

	// Fast-path wait for ready_for_human succeeds immediately.
	waitOut := mustRun("slice", "wait", "--id", "S-2", "--until", "ready_for_human", "--timeout", "1s")
	if !strings.Contains(waitOut, "state=ready_for_human") {
		t.Fatalf("unexpected wait output: %q", waitOut)
	}

	// Timeout wait exits 124.
	var toOut, toErr bytes.Buffer
	code = run([]string{"--db", db, "slice", "wait", "--id", "S-2", "--until", "merged", "--timeout", "150ms"}, &toOut, &toErr)
	if code != 124 {
		t.Fatalf("expected timeout exit 124, got %d", code)
	}
}
