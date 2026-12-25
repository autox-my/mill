//go:build counterexample

package ingest_test

import (
	"testing"

	"github.com/autox-my/mill/internal/ingest"
)

// CE-ING-01: ResolveSliceID falls back to returning the raw branch/commit text when no slice
// token is present, and matches lowercase tokens like "utf-8" before real slice IDs like "S-42".
func TestCounterexample_ResolveSliceIDFalsePositiveAndRawFallback(t *testing.T) {
	if got := ingest.ResolveSliceID("", "fix/typo"); got != "" {
		t.Errorf("counterexample: ResolveSliceID(\"\", \"fix/typo\") returned %q instead of empty string", got)
	}
	if got := ingest.ResolveSliceID("", "fix utf-8 encoding for S-42"); got != "S-42" {
		t.Errorf("counterexample: ResolveSliceID matched lowercase token %q instead of S-42", got)
	}
}
