//go:build counterexample

package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/autox-my/mill/internal/domain"
	"github.com/autox-my/mill/internal/mcp"
	"github.com/autox-my/mill/internal/store"
)

func runSingleMCPRequest(t *testing.T, srv *mcp.Server, reqLine string) map[string]any {
	t.Helper()
	var out bytes.Buffer
	if err := srv.Serve(context.Background(), strings.NewReader(reqLine+"\n"), &out); err != nil {
		t.Fatalf("serve mcp: %v", err)
	}
	var resp map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &resp); err != nil {
		t.Fatalf("decode mcp response %q: %v", out.String(), err)
	}
	return resp
}

// CE-MCP-01: set_slice_needs marks "needs" as a required argument in its InputSchema,
// yet omitting "needs" in tools/call returns success and silently wipes existing dependencies.
func TestCounterexample_SetSliceNeedsOmittedNeedsSilentlyWipesDependencies(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "mcp.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	ctx := context.Background()
	_ = st.CreateSlice(ctx, domain.Slice{ID: "DEP-1", Repo: "autox-my/mill", Title: "Dep"})
	_ = st.CreateSlice(ctx, domain.Slice{ID: "S-1", Repo: "autox-my/mill", Title: "Child", Needs: []string{"DEP-1"}})

	srv := mcp.NewServer(st)
	resp := runSingleMCPRequest(t, srv, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"set_slice_needs","arguments":{"slice_id":"S-1"}}}`)

	got, _ := st.GetSlice(ctx, "S-1")
	if resp["error"] == nil || len(got.Needs) != 1 {
		t.Errorf("counterexample: omitting required 'needs' returned resp=%v and wiped S-1 needs to %v", resp, got.Needs)
	}
}

// CE-MCP-02: claim_slice multiplies ttl_sec by time.Second without overflow protection;
// ttl_sec=18446744075 wraps int64 nanoseconds into a positive ~1.29s lease and succeeds.
func TestCounterexample_ClaimSliceTTLSecInt64OverflowCreatesTinyLease(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "mcp-ttl.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	_ = st.CreateSlice(context.Background(), domain.Slice{ID: "S-TTL", Repo: "autox-my/mill", Title: "TTL overflow"})

	srv := mcp.NewServer(st)
	resp := runSingleMCPRequest(t, srv, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"claim_slice","arguments":{"slice_id":"S-TTL","owner":"bot","ttl_sec":18446744075}}}`)

	if resp["error"] == nil {
		resMap, _ := resp["result"].(map[string]any)
		isErr, _ := resMap["isError"].(bool)
		if !isErr {
			t.Errorf("counterexample: overflowing ttl_sec=18446744075 succeeded in MCP claim_slice: %v", resp)
		}
	}
}
