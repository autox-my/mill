package httpapi_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/autox-my/mill/internal/domain"
	"github.com/autox-my/mill/internal/httpapi"
	"github.com/autox-my/mill/internal/store"
)

func TestFreshnessKind_IdempotentCreateAndKindFilter(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	h := httpapi.NewHandler(st, "test-secret")
	doReq := func(method, target string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, target, &buf)
		req.Header.Set("Authorization", "Bearer test-secret")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// 1. Create a normal feature slice (default kind) and a freshness slice idempotently.
	if rec := doReq(http.MethodPost, "/slices", domain.Slice{ID: "S-1", Repo: "org/mill", Title: "Feature"}); rec.Code != http.StatusCreated {
		t.Fatalf("create feature = %d %s", rec.Code, rec.Body.String())
	}
	fresh := domain.Slice{ID: "FRESH-202612-mill", Repo: "org/mill", Title: "Monthly freshness audit", Kind: domain.KindFreshness}
	if rec := doReq(http.MethodPost, "/slices?idempotent=1", fresh); rec.Code != http.StatusCreated {
		t.Fatalf("first idempotent create = %d %s", rec.Code, rec.Body.String())
	}
	// Duplicate with idempotent=1 returns 200 OK with existing slice.
	dupRec := doReq(http.MethodPost, "/slices?idempotent=1", fresh)
	if dupRec.Code != http.StatusOK {
		t.Fatalf("duplicate idempotent create = %d %s, want 200", dupRec.Code, dupRec.Body.String())
	}
	var dupSl domain.Slice
	if err := json.Unmarshal(dupRec.Body.Bytes(), &dupSl); err != nil || dupSl.ID != "FRESH-202612-mill" || dupSl.Kind != domain.KindFreshness {
		t.Fatalf("unexpected duplicate slice payload: %+v (%v)", dupSl, err)
	}
	// Duplicate without idempotent returns 409 Conflict.
	if rec := doReq(http.MethodPost, "/slices", fresh); rec.Code != http.StatusConflict {
		t.Fatalf("non-idempotent duplicate = %d, want 409", rec.Code)
	}

	// 2. GET /slices?kind=freshness returns only freshness slices; bogus kind returns 400.
	listRec := doReq(http.MethodGet, "/slices?kind=freshness", nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list freshness = %d %s", listRec.Code, listRec.Body.String())
	}
	var listed []domain.Slice
	if err := json.Unmarshal(listRec.Body.Bytes(), &listed); err != nil || len(listed) != 1 || listed[0].ID != "FRESH-202612-mill" {
		t.Fatalf("unexpected freshness list: %+v (%v)", listed, err)
	}
	if rec := doReq(http.MethodGet, "/slices?kind=bogus", nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid kind list = %d, want 400", rec.Code)
	}

	// 3. POST /slices/claim-next with kind=freshness claims FRESH-202612-mill (skipping older S-1).
	claimRec := doReq(http.MethodPost, "/slices/claim-next", map[string]any{
		"kind":  "freshness",
		"owner": "freshness-worker",
		"ttl":   "30m",
	})
	if claimRec.Code != http.StatusOK {
		t.Fatalf("claim-next freshness = %d %s", claimRec.Code, claimRec.Body.String())
	}
	var claimed domain.Slice
	if err := json.Unmarshal(claimRec.Body.Bytes(), &claimed); err != nil || claimed.ID != "FRESH-202612-mill" {
		t.Fatalf("unexpected claimed freshness slice: %+v (%v)", claimed, err)
	}
}
