package httpclient_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/autox-my/mill/internal/httpclient"
)

func TestVerified_ClientErrorsNeverLeakAPIToken(t *testing.T) {
	const secretToken = "mill-super-secret-token-998877"

	// 1. HTTP 401 and 500 error responses.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/stats" {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"boom"}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
	}))
	defer srv.Close()

	c, err := httpclient.New(srv.URL, secretToken)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	if _, err := c.ListSlices(context.Background(), ""); err == nil || strings.Contains(err.Error(), secretToken) {
		t.Fatalf("401 error unexpected or leaked token: %v", err)
	}
	if _, err := c.Stats(context.Background()); err == nil || strings.Contains(err.Error(), secretToken) {
		t.Fatalf("500 error unexpected or leaked token: %v", err)
	}

	// 2. Context timeout error.
	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer slowSrv.Close()

	cSlow, err := httpclient.New(slowSrv.URL, secretToken)
	if err != nil {
		t.Fatalf("new slow client: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := cSlow.Stats(ctx); err == nil || strings.Contains(err.Error(), secretToken) {
		t.Fatalf("timeout error unexpected or leaked token: %v", err)
	}
}
