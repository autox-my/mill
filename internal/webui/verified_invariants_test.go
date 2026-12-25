package webui_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/autox-my/mill/internal/domain"
	"github.com/autox-my/mill/internal/webui"
)

func extractTSUnion(t *testing.T, src, typeName string) []string {
	t.Helper()
	re := regexp.MustCompile(`(?s)export type ` + regexp.QuoteMeta(typeName) + `\s*=(.*?);`)
	m := re.FindStringSubmatch(src)
	if len(m) < 2 {
		t.Fatalf("type %s not found in web/src/types/mill.ts", typeName)
	}
	litRe := regexp.MustCompile(`"([^"]+)"`)
	var vals []string
	for _, lm := range litRe.FindAllStringSubmatch(m[1], -1) {
		vals = append(vals, lm[1])
	}
	return vals
}

func TestVerified_CrossLayerEnumParityBetweenDomainAndWebTypes(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "types", "mill.ts"))
	if err != nil {
		t.Fatalf("read mill.ts: %v", err)
	}
	src := string(raw)

	wantStates := make([]string, 0, len(domain.ValidStates()))
	for _, s := range domain.ValidStates() {
		wantStates = append(wantStates, string(s))
	}
	if got := extractTSUnion(t, src, "SliceState"); !slices.Equal(got, wantStates) {
		t.Errorf("TS SliceState = %v, want %v", got, wantStates)
	}
	if got := extractTSUnion(t, src, "Verdict"); !slices.Equal(got, []string{"pending", "GREEN", "RED", "UNDECIDABLE"}) {
		t.Errorf("TS Verdict = %v", got)
	}
	if got := extractTSUnion(t, src, "RiskLevel"); !slices.Equal(got, []string{"low", "medium", "high"}) {
		t.Errorf("TS RiskLevel = %v", got)
	}
	if got := extractTSUnion(t, src, "SliceKind"); !slices.Equal(got, []string{"feature", "freshness", "maintenance"}) {
		t.Errorf("TS SliceKind = %v", got)
	}
}

func TestVerified_WebUIReadOnlySurfaceAndBootstrapEscaping(t *testing.T) {
	// 1. Scan web/src/ to verify no fetch/API mutations target /slices, /runs, claims/, or .intent/.
	webSrc := filepath.Join("..", "..", "web", "src")
	mutationRe := regexp.MustCompile(`(?i)method\s*:\s*["'](POST|PUT|PATCH|DELETE)["']`)
	err := filepath.WalkDir(webSrc, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || (!strings.HasSuffix(p, ".ts") && !strings.HasSuffix(p, ".tsx")) {
			return err
		}
		b, readErr := os.ReadFile(p)
		if readErr != nil {
			return readErr
		}
		content := string(b)
		for _, loc := range mutationRe.FindAllStringIndex(content, -1) {
			start := max(0, loc[0]-120)
			end := min(len(content), loc[1]+120)
			ctxWindow := content[start:end]
			if !strings.Contains(ctxWindow, "/auth/login") && !strings.Contains(ctxWindow, "/auth/logout") {
				t.Errorf("unexpected write HTTP call outside /auth/{login,logout} in %s: %q", p, ctxWindow)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk web/src: %v", err)
	}

	// 2. Verify BoardAppHTML escapes </script> and line separators in bootstrap JSON.
	html, err := webui.BoardAppHTML(map[string]string{
		"payload": "</script><img src=x onerror=alert(1)>\u2028\u2029",
	})
	if err != nil {
		t.Fatalf("BoardAppHTML: %v", err)
	}
	if strings.Contains(html, "</script><img") {
		t.Fatal("BoardAppHTML failed to escape </script> inside bootstrap JSON")
	}
	if strings.Contains(html, "\u2028") || strings.Contains(html, "\u2029") {
		t.Fatal("BoardAppHTML failed to escape U+2028/U+2029 line separators")
	}
}
