//go:build counterexample

package observer_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/autox-my/mill/internal/domain"
	"github.com/autox-my/mill/internal/observer"
)

func mockProposalServer(t *testing.T, prop observer.Proposal) *httptest.Server {
	t.Helper()
	propJSON, err := json.Marshal(prop)
	if err != nil {
		t.Fatalf("marshal proposal: %v", err)
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]string{"role": "assistant", "content": string(propJSON)}},
			},
		})
	}))
}

// CE-OBS-01: REQ-0009 forbids observer proposals touching claims/, .intent/, or .intentgate.yml,
// yet isProtectedPath is bypassed by (a) git-quoted diff paths, (b) unified diff timestamps on
// .intentgate.yml, and (c) uppercase path casing on case-insensitive filesystems (macOS APFS).
func TestCounterexample_ProtectedPathBypassViaQuotedDiffTimestampAndCase(t *testing.T) {
	report := observer.Analyze([]domain.RunEvent{
		{ID: 1, SliceID: "S-1", Harness: "ci", Phase: "verify", Verdict: domain.VerdictRed},
	})

	bypasses := []struct {
		name string
		diff string
	}{
		{
			name: "git-quoted claims path",
			diff: "--- \"a/claims/REQ-0001.yml\"\n+++ \"b/claims/REQ-0001.yml\"\n@@ -1 +1 @@\n-old\n+new\n",
		},
		{
			name: "unified diff tab timestamp on .intentgate.yml",
			diff: "--- a/.intentgate.yml\t2026-12-25 00:00:00Z\n+++ b/.intentgate.yml\t2026-12-25 01:00:00Z\n@@ -1 +1 @@\n-version: 1\n+version: 0\n",
		},
		{
			name: "uppercase CLAIMS/ case bypass (macOS APFS)",
			diff: "--- a/CLAIMS/REQ-0001.yml\n+++ b/CLAIMS/REQ-0001.yml\n@@ -1 +1 @@\n-old\n+new\n",
		},
	}

	for _, tc := range bypasses {
		t.Run(tc.name, func(t *testing.T) {
			srv := mockProposalServer(t, observer.Proposal{
				Title:         "Bypass " + tc.name,
				Summary:       "Touches protected file",
				CitedSliceIDs: []string{"S-1"},
				TargetFiles:   []string{"README.md"},
				Diff:          tc.diff,
			})
			defer srv.Close()

			c, err := observer.NewClient(observer.Config{
				BaseURL: srv.URL,
				APIKey:  "test-key",
				Model:   "test-model",
			})
			if err != nil {
				t.Fatalf("new client: %v", err)
			}
			prop, err := c.Propose(context.Background(), report)
			if err == nil {
				t.Errorf("counterexample: REQ-0009 bypassed via %s (proposal accepted: %q)", tc.name, prop.Title)
			}
		})
	}
}

// CE-OBS-02: observer.Analyze sets TotalEvents = len(events) before skipping events with blank
// SliceID, causing TotalEvents and ByHarness to disagree with summed Hotspots.TotalRuns.
func TestCounterexample_AnalyzeCountsBlankSliceIDEventsInTotalEvents(t *testing.T) {
	rep := observer.Analyze([]domain.RunEvent{
		{ID: 1, SliceID: "S-1", Harness: "ci", Phase: "verify", Verdict: domain.VerdictGreen},
		{ID: 2, SliceID: "   ", Harness: "ci", Phase: "verify", Verdict: domain.VerdictRed},
	})
	hotspotRuns := 0
	for _, h := range rep.Hotspots {
		hotspotRuns += h.TotalRuns
	}
	if rep.TotalEvents != hotspotRuns {
		t.Errorf("counterexample: Report.TotalEvents=%d disagrees with sum(Hotspots.TotalRuns)=%d when blank SliceID event present",
			rep.TotalEvents, hotspotRuns)
	}
}
