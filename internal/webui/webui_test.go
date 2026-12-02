package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Proves REQ-0011: embedded web UI serves static shell assets and rejects missing paths.
func TestWebUI_ServesEmbeddedAssets(t *testing.T) {
	h := Handler()

	cases := []struct {
		path        string
		wantCode    int
		wantType    string
		wantContain []string
	}{
		{"/", http.StatusOK, "text/html", []string{"<title>mill</title>", "kpi-cycle-time", "kpi-spend", "telemetry-tbody"}},
		{"/static/app.css", http.StatusOK, "text/css", []string{"--accent:", ".risk-high", ".slice-card-high-risk"}},
		{"/static/app.js", http.StatusOK, "javascript", []string{"/auth/login", "riskBadge", "riskRank", "formatCost", "renderTelemetry"}},
		{"/static/missing.js", http.StatusNotFound, "", nil},
	}

	for _, tc := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		h.ServeHTTP(rec, req)
		if rec.Code != tc.wantCode {
			t.Errorf("GET %s status = %d, want %d", tc.path, rec.Code, tc.wantCode)
		}
		if tc.wantType != "" && !strings.Contains(rec.Header().Get("Content-Type"), tc.wantType) {
			t.Errorf("GET %s content-type = %q, want %q", tc.path, rec.Header().Get("Content-Type"), tc.wantType)
		}
		for _, sub := range tc.wantContain {
			if !strings.Contains(rec.Body.String(), sub) {
				t.Errorf("GET %s missing %q", tc.path, sub)
			}
		}
		if tc.wantCode == http.StatusOK && rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("GET %s missing nosniff header", tc.path)
		}
	}
}

func TestBoardAppHTML_InlinesAssetsAndBootstrap(t *testing.T) {
	bootstrap := map[string]any{
		"slices": []map[string]any{
			{"id": "S-1", "title": "Close </script> safely\u2028\u2029"},
		},
	}

	html, err := BoardAppHTML(bootstrap)
	if err != nil {
		t.Fatalf("BoardAppHTML returned error: %v", err)
	}

	if strings.Contains(html, `<link rel="stylesheet" href="/static/app.css">`) {
		t.Error("expected stylesheet link to be replaced")
	}
	if strings.Contains(html, `<script type="module" src="/static/app.js"></script>`) {
		t.Error("expected module script src to be replaced")
	}
	if !strings.Contains(html, "<style>") || !strings.Contains(html, "--accent:") {
		t.Error("expected inline app.css inside <style>")
	}
	if !strings.Contains(html, "<script type=\"module\">") || !strings.Contains(html, "window.__MILL_BOOTSTRAP__") {
		t.Error("expected inline app.js and bootstrap script")
	}
	if strings.Contains(html, "Close </script>") {
		t.Error("expected </script> inside bootstrap JSON to be escaped")
	}
	if strings.Contains(html, "\u2028") || strings.Contains(html, "\u2029") {
		t.Error("expected U+2028 and U+2029 to be escaped")
	}

	noBootstrap, err := BoardAppHTML(nil)
	if err != nil {
		t.Fatalf("BoardAppHTML(nil) returned error: %v", err)
	}
	if strings.Contains(noBootstrap, "window.__MILL_BOOTSTRAP__ =") {
		t.Error("expected no bootstrap assignment when bootstrap is nil")
	}
}

func TestWebUI_HardenedContract(t *testing.T) {
	indexBytes, err := staticFS.ReadFile("static/index.html")
	if err != nil {
		t.Fatalf("read index.html: %v", err)
	}
	cssBytes, err := staticFS.ReadFile("static/app.css")
	if err != nil {
		t.Fatalf("read app.css: %v", err)
	}
	jsBytes, err := staticFS.ReadFile("static/app.js")
	if err != nil {
		t.Fatalf("read app.js: %v", err)
	}

	index := string(indexBytes)
	css := string(cssBytes)
	js := string(jsBytes)

	for _, want := range []string{`id="boot-loading"`, `id="sync-retry-btn"`} {
		if !strings.Contains(index, want) {
			t.Errorf("index.html missing hardened element %q", want)
		}
	}
	for _, want := range []string{".sync-status.is-error", ":disabled"} {
		if !strings.Contains(css, want) {
			t.Errorf("app.css missing hardened rule %q", want)
		}
	}
	if strings.Contains(js, "claude@mac") {
		t.Error("app.js must not hardcode claude@mac in claim CLI")
	}
	for _, want := range []string{
		"Invalid API token",
		"Static snapshot",
		"copyWithFeedback",
		"data-slice-id",
		`drawer.open`,
	} {
		if !strings.Contains(js, want) {
			t.Errorf("app.js missing hardened behavior %q", want)
		}
	}
}

func TestWebUI_AccessibilityContract(t *testing.T) {
	indexBytes, err := staticFS.ReadFile("static/index.html")
	if err != nil {
		t.Fatalf("read index.html: %v", err)
	}
	cssBytes, err := staticFS.ReadFile("static/app.css")
	if err != nil {
		t.Fatalf("read app.css: %v", err)
	}
	jsBytes, err := staticFS.ReadFile("static/app.js")
	if err != nil {
		t.Fatalf("read app.js: %v", err)
	}

	index := string(indexBytes)
	css := string(cssBytes)
	js := string(jsBytes)

	for _, want := range []string{
		`role="tablist"`,
		`role="tab"`,
		`aria-selected="true"`,
		`aria-controls="board-panel"`,
		`role="tabpanel"`,
		`aria-labelledby="tab-board"`,
		`<h1 class="wordmark">mill</h1>`,
		`<main class="app-main">`,
	} {
		if !strings.Contains(index, want) {
			t.Errorf("index.html missing a11y markup %q", want)
		}
	}
	if strings.Contains(index, `id="sync-status" class="sync-status" aria-live="polite"`) {
		t.Error("index.html must not put aria-live=\"polite\" on routine 10s #sync-status")
	}
	if !strings.Contains(css, ":focus-visible") {
		t.Error("app.css missing :focus-visible keyboard focus styles")
	}
	for _, want := range []string{
		`"aria-selected"`,
		`"ArrowRight"`,
		`setAttribute("role", "alert")`,
	} {
		if !strings.Contains(js, want) {
			t.Errorf("app.js missing a11y behavior %q", want)
		}
	}
}

func TestWebUI_RatificationConsoleContract(t *testing.T) {
	indexBytes, err := staticFS.ReadFile("static/index.html")
	if err != nil {
		t.Fatalf("read index.html: %v", err)
	}
	cssBytes, err := staticFS.ReadFile("static/app.css")
	if err != nil {
		t.Fatalf("read app.css: %v", err)
	}
	jsBytes, err := staticFS.ReadFile("static/app.js")
	if err != nil {
		t.Fatalf("read app.js: %v", err)
	}

	index := string(indexBytes)
	css := string(cssBytes)
	js := string(jsBytes)

	for _, want := range []string{
		`id="exception-bar"`,
		`id="board-secondary"`,
		`id="drawer-brief"`,
		`id="copy-checkout-btn"`,
		`id="copy-check-btn"`,
		`Hotspot slices`,
		`Recurring failure patterns`,
		`Model &amp; harness telemetry`,
	} {
		if !strings.Contains(index, want) {
			t.Errorf("index.html missing ratification console markup %q", want)
		}
	}
	for _, want := range []string{
		".exception-bar",
		".board-secondary",
		".brief-banner",
		"::selection",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("app.css missing ratification console rule %q", want)
		}
	}
	for _, want := range []string{
		"prefers-color-scheme: dark",
		"renderExceptionBar",
		"git fetch && git checkout",
		"./scripts/check.sh",
		"formatDuration(r.duration_sec)",
	} {
		if !strings.Contains(js, want) {
			t.Errorf("app.js missing ratification console behavior %q", want)
		}
	}
}

func TestWebUI_TeamCoordinationContract(t *testing.T) {
	indexBytes, err := staticFS.ReadFile("static/index.html")
	if err != nil {
		t.Fatalf("read index.html: %v", err)
	}
	cssBytes, err := staticFS.ReadFile("static/app.css")
	if err != nil {
		t.Fatalf("read app.css: %v", err)
	}
	jsBytes, err := staticFS.ReadFile("static/app.js")
	if err != nil {
		t.Fatalf("read app.js: %v", err)
	}

	index := string(indexBytes)
	css := string(cssBytes)
	js := string(jsBytes)

	for _, want := range []string{
		`id="clear-filters-btn"`,
		`id="hotspots-scope-chip"`,
		`Global · all repos`,
		`id="boot-error"`,
		`id="boot-retry-btn"`,
		`id="sr-announcer"`,
	} {
		if !strings.Contains(index, want) {
			t.Errorf("index.html missing team coordination markup %q", want)
		}
	}
	for _, want := range []string{
		".lane-chevron",
		".card-lease-expired",
		".scope-chip",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("app.css missing team coordination rule %q", want)
		}
	}
	for _, want := range []string{
		"history.replaceState",
		"URLSearchParams",
		"card-lease-expired",
		"urgencyRank",
		"showBootError",
		"sr-announcer",
	} {
		if !strings.Contains(js, want) {
			t.Errorf("app.js missing team coordination behavior %q", want)
		}
	}
}

func TestWebUI_TriageBenchContract(t *testing.T) {
	indexBytes, err := staticFS.ReadFile("static/index.html")
	if err != nil {
		t.Fatalf("read index.html: %v", err)
	}
	cssBytes, err := staticFS.ReadFile("static/app.css")
	if err != nil {
		t.Fatalf("read app.css: %v", err)
	}
	jsBytes, err := staticFS.ReadFile("static/app.js")
	if err != nil {
		t.Fatalf("read app.js: %v", err)
	}

	index := string(indexBytes)
	css := string(cssBytes)
	js := string(jsBytes)

	for _, want := range []string{
		`id="filter-bar"`,
		`id="drawer-commands"`,
		`id="cmd-checkout-code"`,
		`id="cmd-claim-code"`,
	} {
		if !strings.Contains(index, want) {
			t.Errorf("index.html missing triage bench markup %q", want)
		}
	}
	for _, want := range []string{
		".filter-bar",
		".cmd-list",
		"position: sticky",
		"aria-pressed=\"true\"",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("app.css missing triage bench rule %q", want)
		}
	}
	if strings.Contains(js, "--owner <owner>") {
		t.Error("app.js must not use shell-breaking --owner <owner> placeholder")
	}
	for _, want := range []string{
		`--owner "$USER"`,
		"quickFilter",
		"hidden by filters",
		"aria-pressed",
		"plural(",
	} {
		if !strings.Contains(js, want) {
			t.Errorf("app.js missing triage bench behavior %q", want)
		}
	}
}

func TestWebUI_CraftBarQuickWins(t *testing.T) {
	cssBytes, err := staticFS.ReadFile("static/app.css")
	if err != nil {
		t.Fatalf("read app.css: %v", err)
	}
	jsBytes, err := staticFS.ReadFile("static/app.js")
	if err != nil {
		t.Fatalf("read app.js: %v", err)
	}
	css := string(cssBytes)
	js := string(jsBytes)

	if !strings.Contains(css, "--amber: #9a3412;") {
		t.Error("app.css light-mode --amber must be #9a3412 for WCAG AA contrast")
	}
	for _, want := range []string{
		"Session expired. Sign in again to continue.",
		"Promise.allSettled",
		`#${r.id}`,
	} {
		if !strings.Contains(js, want) {
			t.Errorf("app.js missing craft quick-win %q", want)
		}
	}
}
