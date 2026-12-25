package webhooks_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/autox-my/mill/internal/store"
	"github.com/autox-my/mill/internal/webhooks"
)

func hmacHex(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func TestVerified_HMACAuthAndOversizedBodyProtection(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "wh-verified.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	ds, err := webhooks.OpenDeliveryStore(dbPath)
	if err != nil {
		t.Fatalf("open deliveries: %v", err)
	}
	defer ds.Close()

	// Empty secret fails safe with 503.
	unconfigured := webhooks.NewHandler(webhooks.Config{Store: st, Deliveries: ds})
	rec := httptest.NewRecorder()
	unconfigured.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/webhooks/forgejo", bytes.NewReader([]byte(`{}`))))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("empty secret: got %d, want 503", rec.Code)
	}

	h := webhooks.NewHandler(webhooks.Config{
		Store:         st,
		Deliveries:    ds,
		ForgejoSecret: "wh-secret-123",
	})

	body := []byte(`{"action":"labeled"}`)
	badSigs := []string{
		"",
		"sha256=not-hex",
		"sha256=deadbeef",
		"sha256=" + hmacHex("wrong-secret", body),
		"sha256=" + hmacHex("wh-secret-123", []byte(`{"action":"tampered"}`)),
	}
	for _, sig := range badSigs {
		req := httptest.NewRequest(http.MethodPost, "/webhooks/forgejo", bytes.NewReader(body))
		if sig != "" {
			req.Header.Set("X-Forgejo-Signature", sig)
		}
		r := httptest.NewRecorder()
		h.ServeHTTP(r, req)
		if r.Code != http.StatusUnauthorized {
			t.Errorf("bad sig %q: got %d, want 401", sig, r.Code)
		}
	}

	// Oversized payload (> 1 MiB) returns 413 Request Entity Too Large.
	big := bytes.Repeat([]byte("x"), (1<<20)+100)
	bigReq := httptest.NewRequest(http.MethodPost, "/webhooks/forgejo", bytes.NewReader(big))
	bigReq.Header.Set("X-Forgejo-Signature", "sha256="+hmacHex("wh-secret-123", big))
	bigRec := httptest.NewRecorder()
	h.ServeHTTP(bigRec, bigReq)
	if bigRec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized webhook: got %d, want 413", bigRec.Code)
	}
}

func TestVerified_ConcurrentDuplicateDeliveryRaceProcessesOnce(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "wh-race.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	ds, err := webhooks.OpenDeliveryStore(dbPath)
	if err != nil {
		t.Fatalf("open deliveries: %v", err)
	}
	defer ds.Close()

	h := webhooks.NewHandler(webhooks.Config{
		Store:         st,
		Deliveries:    ds,
		ForgejoSecret: "race-secret",
	})
	payload := []byte(`{
		"action": "opened",
		"pull_request": {"number": 1, "title": "Feature S-77", "merged": false, "head": {"ref": "feature/s-77-race"}},
		"repository": {"full_name": "autox-my/mill"}
	}`)
	sig := "sha256=" + hmacHex("race-secret", payload)

	var created, duplicates atomic.Int32
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			req := httptest.NewRequest(http.MethodPost, "/webhooks/forgejo", bytes.NewReader(payload))
			req.Header.Set("X-Forgejo-Event", "pull_request")
			req.Header.Set("X-Forgejo-Delivery", "same-delivery-race-1")
			req.Header.Set("X-Forgejo-Signature", sig)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			var resp map[string]string
			_ = json.Unmarshal(rec.Body.Bytes(), &resp)
			switch resp["status"] {
			case "created":
				created.Add(1)
			case "duplicate":
				duplicates.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()

	if created.Load() != 1 || duplicates.Load() != 15 {
		t.Fatalf("expected 1 created and 15 duplicates, got created=%d duplicates=%d", created.Load(), duplicates.Load())
	}
}
