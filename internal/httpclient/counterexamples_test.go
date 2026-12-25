//go:build counterexample

package httpclient_test

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/autox-my/mill/internal/domain"
	"github.com/autox-my/mill/internal/httpapi"
	"github.com/autox-my/mill/internal/httpclient"
	"github.com/autox-my/mill/internal/store"
)

// CE-CLI-01: ValidateSliceCreate accepts slice IDs containing "/" or ".." (e.g. "a/b", ".."),
// which succeed on POST /slices but break GET /slices/{id} over httpclient because net/http
// ServeMux cleans ".." (301 redirect) and rejects escaped "%2F" path segments.
func TestCounterexample_SpecialCharSliceIDBreaksHTTPRoundTrip(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "client.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	srv := httptest.NewServer(httpapi.NewHandler(st, "test-token"))
	defer srv.Close()

	c, err := httpclient.New(srv.URL, "test-token")
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	ctx := context.Background()
	for _, id := range []string{"a/b", ".."} {
		if err := c.CreateSlice(ctx, domain.Slice{ID: id, Repo: "autox-my/mill", Title: "Special ID " + id}); err != nil {
			t.Fatalf("CreateSlice(%q) unexpectedly failed: %v", id, err)
		}
		got, err := c.GetSlice(ctx, id)
		if err != nil || got.ID != id {
			t.Errorf("counterexample: CreateSlice(%q) succeeded, but GetSlice(%q) failed round-trip (got=%q, err=%v)",
				id, id, got.ID, err)
		}
	}
}
