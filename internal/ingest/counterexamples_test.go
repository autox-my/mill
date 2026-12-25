package ingest_test

import (
	"slices"
	"testing"

	"github.com/autox-my/mill/internal/ingest"
)

// CE-ING-01: ExtractSliceIDFromBranch returns ("", false) on non-slice branches, ExtractSliceIDsFromText
// extracts all uppercase slice IDs without matching lowercase tokens like "utf-8", and ResolveSliceID
// prefers real uppercase slice IDs over lowercase false positives.
func TestCounterexample_ResolveSliceIDFalsePositiveAndRawFallback(t *testing.T) {
	if got, ok := ingest.ExtractSliceIDFromBranch("fix/typo"); ok || got != "" {
		t.Errorf("ExtractSliceIDFromBranch(\"fix/typo\") = (%q, %v), want (\"\", false)", got, ok)
	}
	if got := ingest.ResolveSliceID("", "fix utf-8 encoding for S-42"); got != "S-42" {
		t.Errorf("ResolveSliceID matched %q instead of S-42", got)
	}
	if got := ingest.ExtractSliceIDsFromText("Merge S-10 and S-11; fix utf-8"); !slices.Equal(got, []string{"S-10", "S-11"}) {
		t.Errorf("ExtractSliceIDsFromText = %v, want [S-10 S-11]", got)
	}
}
