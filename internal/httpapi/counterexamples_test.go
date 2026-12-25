package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/autox-my/mill/internal/domain"
	"github.com/autox-my/mill/internal/httpapi"
	"github.com/autox-my/mill/internal/store"
)

func newCounterexampleAPI(t *testing.T, token string) (http.Handler, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return httpapi.NewHandler(st, token), st
}

// CE-HTTP-01: GET /observer/report?limit=N has no upper bound cap (unlike GET /api/runs
// which caps at domain.MaxRunLimit=500), allowing a single request to load unbounded rows
// into memory on a 512 MB LXC.
func TestCounterexample_ObserverReportHasUnboundedLimit(t *testing.T) {
	h, st := newCounterexampleAPI(t, "secret-token")
	ctx := context.Background()
	if err := st.CreateSlice(ctx, domain.Slice{ID: "S-OBS", Repo: "autox-my/mill", Title: "Observer load"}); err != nil {
		t.Fatalf("create slice: %v", err)
	}
	const totalRuns = domain.MaxRunLimit + 50
	for i := 0; i < totalRuns; i++ {
		if _, err := st.RecordRun(ctx, domain.RunEvent{
			SliceID: "S-OBS", Harness: "ci", Phase: "verify", Verdict: domain.VerdictGreen,
		}); err != nil {
			t.Fatalf("record run %d: %v", i, err)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/observer/report?limit=999999", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var rep struct {
		TotalEvents int `json:"total_events"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	if rep.TotalEvents > domain.MaxRunLimit {
		t.Errorf("counterexample: GET /observer/report?limit=999999 returned %d events (> MaxRunLimit=%d)",
			rep.TotalEvents, domain.MaxRunLimit)
	}
}

// CE-HTTP-02: NewHandlerWithConfig does not trim APIToken, so a whitespace-only token ("   ")
// passes isConfigured() and permits POST /auth/login instead of failing safe with 503.
func TestCounterexample_WhitespaceOnlyAPITokenDoesNotFailSafe503(t *testing.T) {
	h, _ := newCounterexampleAPI(t, "   ")

	req := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(`{"token":"   "}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("counterexample: whitespace-only APIToken returned HTTP %d (body=%s) instead of 503 fail-safe",
			rec.Code, strings.TrimSpace(rec.Body.String()))
	}
}

// CE-HTTP-03: Browser session cookie minted by POST /auth/login (for the read-only Web UI)
// is accepted on mutating write routes such as POST /slices.
func TestCounterexample_ReadOnlyBrowserCookiePermittedOnWriteEndpoints(t *testing.T) {
	h, _ := newCounterexampleAPI(t, "secret-token")

	loginReq := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(`{"token":"secret-token"}`))
	loginRec := httptest.NewRecorder()
	h.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK || len(loginRec.Result().Cookies()) == 0 {
		t.Fatalf("login failed: %d", loginRec.Code)
	}
	sessionCookie := loginRec.Result().Cookies()[0]

	writeReq := httptest.NewRequest(http.MethodPost, "/slices", strings.NewReader(`{"id":"S-COOKIE-WRITE","repo":"autox-my/mill","title":"Mutated via UI cookie"}`))
	writeReq.AddCookie(sessionCookie)
	writeRec := httptest.NewRecorder()
	h.ServeHTTP(writeRec, writeReq)

	if writeRec.Code == http.StatusCreated {
		t.Errorf("counterexample: read-only UI session cookie succeeded on write route POST /slices (HTTP %d)", writeRec.Code)
	}
}

// CE-HTTP-04: Bodies exceeding the 1 MiB MaxBytesReader cap return 400 Bad Request
// ("invalid json body") instead of 413 Request Entity Too Large.
func TestCounterexample_OversizedBodyReturns400InsteadOf413(t *testing.T) {
	h, _ := newCounterexampleAPI(t, "secret-token")

	oversized := append([]byte(`{"id":"S-BIG","repo":"autox-my/mill","title":"`), bytes.Repeat([]byte("a"), (1<<20)+128)...)
	oversized = append(oversized, []byte(`"}`)...)
	req := httptest.NewRequest(http.MethodPost, "/slices", bytes.NewReader(oversized))
	req.Header.Set("Authorization", "Bearer secret-token")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("counterexample: >1 MiB body returned HTTP %d (%s), want 413 Request Entity Too Large",
			rec.Code, strings.TrimSpace(rec.Body.String()))
	}
}

// CE-HTTP-05: decodeJSON accepts trailing garbage / concatenated second JSON objects without error.
func TestCounterexample_TrailingJSONObjectsSilentlyAccepted(t *testing.T) {
	h, _ := newCounterexampleAPI(t, "secret-token")

	body := `{"id":"S-TRAIL","repo":"autox-my/mill","title":"First"}{"id":"S-INJECTED","state":"merged"}`
	req := httptest.NewRequest(http.MethodPost, "/slices", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer secret-token")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("counterexample: trailing concatenated JSON payload returned HTTP %d instead of 400", rec.Code)
	}
}

// CE-HTTP-06: parseTTL multiplies ttl_seconds by time.Second without overflow checking;
// ttl_seconds=18446744075 wraps int64 nanoseconds to a tiny positive duration (~1.29s)
// and succeeds with 200 OK instead of rejecting with 400 Bad Request.
func TestCounterexample_TTLSecondsInt64OverflowCreatesTinyPositiveLease(t *testing.T) {
	h, st := newCounterexampleAPI(t, "secret-token")
	ctx := context.Background()
	if err := st.CreateSlice(ctx, domain.Slice{ID: "S-OVF", Repo: "autox-my/mill", Title: "TTL overflow"}); err != nil {
		t.Fatalf("create slice: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/slices/S-OVF/claim", strings.NewReader(`{"owner":"alice","ttl_seconds":18446744075}`))
	req.Header.Set("Authorization", "Bearer secret-token")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("counterexample: overflowing ttl_seconds=18446744075 returned HTTP %d (body=%s) instead of 400",
			rec.Code, strings.TrimSpace(rec.Body.String()))
	}
}

type failingStore struct {
	httpapi.Store
	err error
}

func (f failingStore) GetSlice(context.Context, string) (domain.Slice, error) {
	return domain.Slice{}, f.err
}

// CE-HTTP-07: writeError echoes raw internal/database error strings verbatim on HTTP 500,
// leaking filesystem paths and internal SQLite details to API callers.
func TestCounterexample_InternalStoreErrorLeaksRawPathInHTTP500(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "leak.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	secretPath := "/var/lib/mill/internal/prod.db"
	h := httpapi.NewHandler(failingStore{
		Store: st,
		err:   errors.New("sqlite error: unable to open database file " + secretPath),
	}, "secret-token")

	req := httptest.NewRequest(http.MethodGet, "/slices/S-1", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status=%d, want 500", rec.Code)
	}
	if strings.Contains(rec.Body.String(), secretPath) {
		t.Errorf("counterexample: HTTP 500 response leaked raw internal path %q: %s",
			secretPath, strings.TrimSpace(rec.Body.String()))
	}
}

// minimalStore wraps *store.Store exposing ONLY httpapi.Store (without optional kindClaimer).
type minimalStore struct{ inner *store.Store }

func (m minimalStore) CreateSlice(ctx context.Context, sl domain.Slice) error {
	return m.inner.CreateSlice(ctx, sl)
}
func (m minimalStore) GetSlice(ctx context.Context, id string) (domain.Slice, error) {
	return m.inner.GetSlice(ctx, id)
}
func (m minimalStore) ListSlices(ctx context.Context, sf string) ([]domain.Slice, error) {
	return m.inner.ListSlices(ctx, sf)
}
func (m minimalStore) ClaimSlice(ctx context.Context, id, owner string, ttl time.Duration, now time.Time) (domain.Slice, error) {
	return m.inner.ClaimSlice(ctx, id, owner, ttl, now)
}
func (m minimalStore) ClaimNextSlice(ctx context.Context, repo, owner string, ttl time.Duration, now time.Time) (domain.Slice, error) {
	return m.inner.ClaimNextSlice(ctx, repo, owner, ttl, now)
}
func (m minimalStore) RenewLease(ctx context.Context, id, owner string, ttl time.Duration, now time.Time) (domain.Slice, error) {
	return m.inner.RenewLease(ctx, id, owner, ttl, now)
}
func (m minimalStore) SetSliceNeeds(ctx context.Context, id string, needs []string, now time.Time) (domain.Slice, error) {
	return m.inner.SetSliceNeeds(ctx, id, needs, now)
}
func (m minimalStore) BlockSlice(ctx context.Context, id, owner, reason string, now time.Time) (domain.Slice, error) {
	return m.inner.BlockSlice(ctx, id, owner, reason, now)
}
func (m minimalStore) UpdateSliceState(ctx context.Context, id string, next domain.SliceState, v domain.Verdict, r domain.RiskLevel, now time.Time) (domain.Slice, error) {
	return m.inner.UpdateSliceState(ctx, id, next, v, r, now)
}
func (m minimalStore) RecordRun(ctx context.Context, ev domain.RunEvent) (domain.RunEvent, error) {
	return m.inner.RecordRun(ctx, ev)
}
func (m minimalStore) ListRuns(ctx context.Context, sliceID string, limit int) ([]domain.RunEvent, error) {
	return m.inner.ListRuns(ctx, sliceID, limit)
}
func (m minimalStore) QueryRuns(ctx context.Context, f domain.RunFilter) ([]domain.RunEvent, error) {
	return m.inner.QueryRuns(ctx, f)
}
func (m minimalStore) Stats(ctx context.Context) (domain.StatsSummary, error) {
	return m.inner.Stats(ctx)
}

// CE-HTTP-08: When Store implements only httpapi.Store (without optional kindClaimer),
// POST /slices/claim-next silently ignores the requested kind filter and claims a wrong-kind slice.
func TestCounterexample_ClaimNextWithKindSilentlyIgnoredOnMinimalStore(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "min.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	ctx := context.Background()
	if err := st.CreateSlice(ctx, domain.Slice{ID: "S-FEAT", Repo: "autox-my/mill", Title: "Feature slice", Kind: domain.KindFeature}); err != nil {
		t.Fatalf("create: %v", err)
	}

	h := httpapi.NewHandler(minimalStore{inner: st}, "secret-token")
	req := httptest.NewRequest(http.MethodPost, "/slices/claim-next", strings.NewReader(`{"repo":"autox-my/mill","kind":"freshness","owner":"bot","ttl":"5m"}`))
	req.Header.Set("Authorization", "Bearer secret-token")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code == http.StatusOK {
		var sl domain.Slice
		_ = json.Unmarshal(rec.Body.Bytes(), &sl)
		if sl.Kind != domain.KindFreshness {
			t.Errorf("counterexample: requested kind=freshness but claimed slice %s with kind=%q", sl.ID, sl.Kind)
		}
	}
}

// CE-DOM-01 (HTTP ingress): POST /slices rejects non-initial states (claimed/green/ready_for_human/merged).
func TestCounterexample_HTTPCreateSliceRejectsIllegalInitialStates(t *testing.T) {
	h, _ := newCounterexampleAPI(t, "secret-token")
	for _, st := range []string{"claimed", "green", "ready_for_human", "merged"} {
		body := `{"id":"S-INIT-` + st + `","repo":"autox-my/mill","title":"Bypass","state":"` + st + `"}`
		req := httptest.NewRequest(http.MethodPost, "/slices", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer secret-token")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("POST /slices with state=%q returned HTTP %d, want 400", st, rec.Code)
		}
	}
}
