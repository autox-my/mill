package domain_test

import (
	"errors"
	"testing"

	"github.com/autox-my/mill/internal/domain"
)

func TestValidateNeeds_AndCycleDetection(t *testing.T) {
	all := map[string]domain.Slice{
		"S-01": {ID: "S-01", State: domain.StateMerged},
		"S-02": {ID: "S-02", State: domain.StateSpec, Needs: []string{"S-01"}},
		"S-03": {ID: "S-03", State: domain.StateSpec, Needs: []string{"S-02"}},
	}

	if err := domain.ValidateNeeds("S-03", []string{"S-01", "S-02"}, all); err != nil {
		t.Fatalf("expected valid needs, got %v", err)
	}
	if err := domain.ValidateNeeds("S-02", []string{"S-02"}, all); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected self-dep ErrInvalidInput, got %v", err)
	}
	if err := domain.ValidateNeeds("S-02", []string{"MISSING"}, all); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected missing dep ErrNotFound, got %v", err)
	}
	if err := domain.ValidateNeeds("S-01", []string{"S-03"}, all); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected cycle ErrInvalidInput, got %v", err)
	}
}

func TestUnmetNeeds(t *testing.T) {
	all := map[string]domain.Slice{
		"S-01": {ID: "S-01", State: domain.StateMerged},
		"S-02": {ID: "S-02", State: domain.StateGreen},
	}
	unmet := domain.UnmetNeeds(domain.Slice{ID: "S-03", Needs: []string{"S-01", "S-02"}}, all)
	if len(unmet) != 1 || unmet[0] != "S-02" {
		t.Fatalf("got unmet=%v, want [S-02]", unmet)
	}
}

func TestValidateEvidence(t *testing.T) {
	got, err := domain.ValidateEvidence([]string{" https://example.com/ci/1 ", "proof/shot.png", "proof/shot.png", ""})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 2 || got[0] != "https://example.com/ci/1" || got[1] != "proof/shot.png" {
		t.Fatalf("unexpected cleaned evidence: %v", got)
	}

	for _, bad := range []string{"javascript:alert(1)", "DATA:text/html,hi", "vbscript:foo"} {
		if _, err := domain.ValidateEvidence([]string{bad}); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("expected ErrInvalidInput for %q, got %v", bad, err)
		}
	}

	tooMany := make([]string, domain.MaxEvidenceItems+1)
	for i := range tooMany {
		tooMany[i] = "proof/" + string(rune('a'+i)) + ".png"
	}
	if _, err := domain.ValidateEvidence(tooMany); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for >%d items, got %v", domain.MaxEvidenceItems, err)
	}
}

func TestFormatDelegatedOwner(t *testing.T) {
	cases := []struct {
		profile, base, want string
	}{
		{"", "fd", "fd"},
		{"codex", "", "codex"},
		{"codex", "fd", "codex via fd"},
		{"codex", "codex", "codex"},
		{"codex", "antigravity via fd", "codex"},
	}
	for _, tc := range cases {
		if got := domain.FormatDelegatedOwner(tc.profile, tc.base); got != tc.want {
			t.Errorf("FormatDelegatedOwner(%q, %q) = %q, want %q", tc.profile, tc.base, got, tc.want)
		}
	}
}

func TestCanBlockFrom(t *testing.T) {
	if !domain.CanBlockFrom(domain.StateClaimed) || !domain.CanBlockFrom(domain.StateRed) || !domain.CanBlockFrom(domain.StateReadyForHuman) {
		t.Fatal("expected claimed/red/ready_for_human to be blockable")
	}
	if domain.CanBlockFrom(domain.StateSpec) || domain.CanBlockFrom(domain.StateMerged) {
		t.Fatal("expected spec/merged not to be blockable")
	}
}
