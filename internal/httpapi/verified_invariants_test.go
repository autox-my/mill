package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/autox-my/mill/internal/domain"
	"github.com/autox-my/mill/internal/httpapi"
	"github.com/autox-my/mill/internal/store"
)

func openVerifiedAPIStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "verified-api.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestVerified_AuthFailSafeAndRouteProtection(t *testing.T) {
	st := openVerifiedAPIStore(t)
	unconfigured := httpapi.NewHandler(st, "")
	for _, path := range []string{"/slices", "/stats", "/api/runs", "/events", "/auth/session"} {
		rec := httptest.NewRecorder()
		unconfigured.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("unconfigured GET %s: got %d, want 503", path, rec.Code)
		}
	}

	h := httpapi.NewHandler(st, "real-token")
	protected := []string{"/slices", "/slices/S-1/diagnosis", "/runs", "/api/runs", "/stats", "/observer/report", "/events"}
	for _, path := range protected {
		for _, authHdr := range []string{"", "real-token", "Bearer ", "Bearer wrong-token"} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			if authHdr != "" {
				req.Header.Set("Authorization", authHdr)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("GET %s auth=%q: got %d, want 401", path, authHdr, rec.Code)
			}
		}
	}
}

func TestVerified_TailscaleAuthLoopbackAndAllowlistBoundary(t *testing.T) {
	st := openVerifiedAPIStore(t)
	h := httpapi.NewHandlerWithConfig(httpapi.Config{
		Store:                 st,
		APIToken:              "real-token",
		TrustTailscaleHeaders: true,
		TailscaleAllowedUsers: []string{"alice@example.com"},
	})

	cases := []struct {
		name       string
		remoteAddr string
		login      string
		wantCode   int
	}{
		{"spoofed non-loopback rejected", "203.0.113.9:54321", "alice@example.com", http.StatusUnauthorized},
		{"unlisted user on loopback rejected", "127.0.0.1:54321", "mallory@example.com", http.StatusUnauthorized},
		{"empty login on loopback rejected", "127.0.0.1:54321", "", http.StatusUnauthorized},
		{"allowed user on IPv4 loopback accepted", "127.0.0.1:54321", "ALICE@example.com", http.StatusOK},
		{"allowed user on IPv6 loopback accepted", "[::1]:54321", "alice@example.com", http.StatusOK},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/stats", nil)
			req.RemoteAddr = tc.remoteAddr
			if tc.login != "" {
				req.Header.Set("Tailscale-User-Login", tc.login)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.wantCode {
				t.Fatalf("got %d, want %d (body=%s)", rec.Code, tc.wantCode, rec.Body.String())
			}
		})
	}
}

func TestVerified_APIRunsLimitCappedAtMaxRunLimit(t *testing.T) {
	st := openVerifiedAPIStore(t)
	ctx := context.Background()
	if err := st.CreateSlice(ctx, domain.Slice{ID: "S-CAP", Repo: "autox-my/mill", Title: "Cap test"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	for i := 0; i < domain.MaxRunLimit+25; i++ {
		if _, err := st.RecordRun(ctx, domain.RunEvent{
			SliceID: "S-CAP", Harness: "ci", Phase: "verify", Verdict: domain.VerdictGreen,
		}); err != nil {
			t.Fatalf("record run %d: %v", i, err)
		}
	}

	h := httpapi.NewHandler(st, "real-token")
	req := httptest.NewRequest(http.MethodGet, "/api/runs?limit=99999", nil)
	req.Header.Set("Authorization", "Bearer real-token")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d", rec.Code)
	}
	var runs []domain.RunEvent
	if err := json.Unmarshal(rec.Body.Bytes(), &runs); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(runs) != domain.MaxRunLimit {
		t.Fatalf("expected capped len=%d, got %d", domain.MaxRunLimit, len(runs))
	}
}

func TestVerified_IdempotentCreateSliceDoesNotMutateExisting(t *testing.T) {
	st := openVerifiedAPIStore(t)
	h := httpapi.NewHandler(st, "real-token")

	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/slices?idempotent=1", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer real-token")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	r1 := post(`{"id":"S-IDEM","repo":"autox-my/mill","title":"Original","kind":"feature"}`)
	if r1.Code != http.StatusCreated {
		t.Fatalf("first create: %d %s", r1.Code, r1.Body.String())
	}
	r2 := post(`{"id":"S-IDEM","repo":"evil/other","title":"Mutated","kind":"freshness","state":"locked"}`)
	if r2.Code != http.StatusOK {
		t.Fatalf("second idempotent create: %d %s", r2.Code, r2.Body.String())
	}
	var got domain.Slice
	if err := json.Unmarshal(r2.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Repo != "autox-my/mill" || got.Title != "Original" || got.Kind != domain.KindFeature || got.State != domain.StateSpec {
		t.Fatalf("idempotent create mutated existing slice: %+v", got)
	}
}
