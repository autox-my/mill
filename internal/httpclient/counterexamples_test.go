package httpclient_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/autox-my/mill/internal/domain"
	"github.com/autox-my/mill/internal/httpapi"
	"github.com/autox-my/mill/internal/httpclient"
	"github.com/autox-my/mill/internal/store"
)

// CE-CLI-01: CreateSlice rejects path-unsafe slice IDs ("a/b", "..") with ErrInvalidInput
// so unroutable slices cannot break GET /slices/{id} round-trips.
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
		err := c.CreateSlice(ctx, domain.Slice{ID: id, Repo: "autox-my/mill", Title: "Special ID " + id})
		if !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("counterexample: CreateSlice(%q) returned err=%v, want ErrInvalidInput", id, err)
		}
	}
}
