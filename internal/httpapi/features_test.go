package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/autox-my/mill/internal/domain"
	"github.com/autox-my/mill/internal/events"
	"github.com/autox-my/mill/internal/httpapi"
	"github.com/autox-my/mill/internal/store"
)

func TestTailscaleAuth_LoopbackGuardAndAllowlist(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	h := httpapi.NewHandlerWithConfig(httpapi.Config{
		Store:                 st,
		APIToken:              testToken,
		TrustTailscaleHeaders: true,
		TailscaleAllowedUsers: []string{"alice@example.com"},
	})

	// 1. Non-loopback spoofed header MUST be rejected with 401.
	req := httptest.NewRequest(http.MethodGet, "/slices", nil)
	req.RemoteAddr = "192.168.1.50:54321"
	req.Header.Set("Tailscale-User-Login", "alice@example.com")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("non-loopback spoof got %d, want 401", rec.Code)
	}

	// 2. Loopback user not in allowlist MUST be rejected with 401.
	req = httptest.NewRequest(http.MethodGet, "/slices", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("Tailscale-User-Login", "bob@example.com")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("disallowed tailscale user got %d, want 401", rec.Code)
	}

	// 3. Loopback allowed user succeeds on /auth/session and /slices.
	req = httptest.NewRequest(http.MethodGet, "/auth/session", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("Tailscale-User-Login", "alice@example.com")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"tailscale"`) || !strings.Contains(rec.Body.String(), `"alice@example.com"`) {
		t.Fatalf("loopback allowed /auth/session got %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/slices", nil)
	req.RemoteAddr = "[::1]:54321"
	req.Header.Set("Tailscale-User-Login", "alice@example.com")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("loopback ipv6 allowed /slices got %d, want 200", rec.Code)
	}

	// 4. Loopback Tailscale identity takes precedence over an existing session cookie.
	loginRec := doReq(t, h, http.MethodPost, "/auth/login", "", map[string]string{"token": testToken})
	if loginRec.Code != http.StatusOK || len(loginRec.Result().Cookies()) == 0 {
		t.Fatalf("login failed: %d", loginRec.Code)
	}
	req = httptest.NewRequest(http.MethodGet, "/auth/session", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("Tailscale-User-Login", "alice@example.com")
	req.AddCookie(loginRec.Result().Cookies()[0])
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"tailscale"`) {
		t.Fatalf("expected tailscale precedence over cookie, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestHTTP_NeedsBlockClaimNextAndSSE(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	broker := events.NewBroker(32)
	h := httpapi.NewHandlerWithConfig(httpapi.Config{
		Store:    st,
		APIToken: testToken,
		Broker:   broker,
	})
	auth := authHeader(testToken)

	// Create S-1 and S-2, then link S-2 needs S-1.
	if rec := doReq(t, h, http.MethodPost, "/slices", auth, domain.Slice{ID: "S-1", Repo: "org/r", Title: "First"}); rec.Code != http.StatusCreated {
		t.Fatalf("create S-1: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(t, h, http.MethodPost, "/slices", auth, domain.Slice{ID: "S-2", Repo: "org/r", Title: "Second"}); rec.Code != http.StatusCreated {
		t.Fatalf("create S-2: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(t, h, http.MethodPost, "/slices/S-2/needs", auth, map[string]any{"needs": []string{"S-1"}}); rec.Code != http.StatusOK {
		t.Fatalf("set needs: %d %s", rec.Code, rec.Body.String())
	}

	// Claim S-2 directly -> 409 Conflict (unmet deps).
	if rec := doReq(t, h, http.MethodPost, "/slices/S-2/claim", auth, map[string]any{"owner": "a", "ttl": "5m"}); rec.Code != http.StatusConflict {
		t.Fatalf("claim S-2 unmet deps got %d, want 409", rec.Code)
	}

	// Claim next -> gets S-1.
	rec := doReq(t, h, http.MethodPost, "/slices/claim-next", auth, map[string]any{"repo": "org/r", "owner": "codex via fd", "ttl": "5m"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"S-1"`) {
		t.Fatalf("claim-next got %d %s", rec.Code, rec.Body.String())
	}

	// Block S-1 -> moves to ready_for_human with block_reason.
	rec = doReq(t, h, http.MethodPost, "/slices/S-1/block", auth, map[string]any{"owner": "codex via fd", "reason": "Need human sign-off"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"Need human sign-off"`) {
		t.Fatalf("block S-1 got %d %s", rec.Code, rec.Body.String())
	}

	// SSE replay via GET /events?after=1&slice_id=S-1 returns published events cleanly.
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	req := httptest.NewRequest(http.MethodGet, "/events?after=1&slice_id=S-1", nil).WithContext(ctx)
	req.Header.Set("Authorization", auth)
	sseRec := httptest.NewRecorder()
	h.ServeHTTP(sseRec, req)
	if sseRec.Code != http.StatusOK || !strings.Contains(sseRec.Header().Get("Content-Type"), "text/event-stream") {
		t.Fatalf("SSE got %d ct=%q", sseRec.Code, sseRec.Header().Get("Content-Type"))
	}
	if !strings.Contains(sseRec.Body.String(), "event: slice.blocked") {
		t.Fatalf("expected slice.blocked in SSE replay, got: %s", sseRec.Body.String())
	}
}
