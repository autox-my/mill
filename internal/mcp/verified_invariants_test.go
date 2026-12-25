package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/autox-my/mill/internal/domain"
	"github.com/autox-my/mill/internal/httpclient"
	"github.com/autox-my/mill/internal/mcp"
	"github.com/autox-my/mill/internal/store"
)

func execMCP(t *testing.T, srv *mcp.Server, line string) (string, map[string]any) {
	t.Helper()
	var out bytes.Buffer
	if err := srv.Serve(context.Background(), strings.NewReader(line+"\n"), &out); err != nil {
		t.Fatalf("serve mcp: %v", err)
	}
	raw := strings.TrimSpace(out.String())
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("decode %q: %v", raw, err)
	}
	return raw, m
}

func TestVerified_MCPMalformedJSONRPCAndProxyTokenNonLeakage(t *testing.T) {
	const secretToken = "mcp-proxy-secret-token-xyz"
	httpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
	}))
	defer httpSrv.Close()

	client, err := httpclient.New(httpSrv.URL, secretToken)
	if err != nil {
		t.Fatalf("new httpclient: %v", err)
	}
	srv := mcp.NewServer(client)

	cases := []struct {
		name     string
		req      string
		wantCode float64
	}{
		{"parse error", `{not-json`, -32700},
		{"wrong version", `{"jsonrpc":"1.0","id":1,"method":"tools/list"}`, -32600},
		{"unknown method", `{"jsonrpc":"2.0","id":2,"method":"bogus/method"}`, -32601},
		{"unknown tool", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"nope","arguments":{}}}`, -32602},
		{"missing required arg", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"claim_slice","arguments":{"slice_id":"S-1"}}}`, -32602},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, resp := execMCP(t, srv, tc.req)
			errObj, _ := resp["error"].(map[string]any)
			if errObj == nil || errObj["code"] != tc.wantCode {
				t.Fatalf("got %s, want error code %v", raw, tc.wantCode)
			}
		})
	}

	// Remote proxy failure must never leak MILL_API_TOKEN.
	raw, _ := execMCP(t, srv, `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"list_slices","arguments":{}}}`)
	if strings.Contains(raw, secretToken) {
		t.Fatalf("MCP response leaked API token: %s", raw)
	}
}

func TestVerified_MCPEnumSchemaParityWithDomain(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "schema.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	srv := mcp.NewServer(st)

	_, resp := execMCP(t, srv, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	res := resp["result"].(map[string]any)
	tools := res["tools"].([]any)

	byName := make(map[string]map[string]any)
	for _, item := range tools {
		tm := item.(map[string]any)
		byName[tm["name"].(string)] = tm["inputSchema"].(map[string]any)["properties"].(map[string]any)
	}

	wantStates := make([]string, 0, len(domain.ValidStates()))
	for _, s := range domain.ValidStates() {
		wantStates = append(wantStates, string(s))
	}
	wantVerdicts := []string{string(domain.VerdictPending), string(domain.VerdictGreen), string(domain.VerdictRed), string(domain.VerdictUndecidable)}
	wantRisks := []string{string(domain.RiskLow), string(domain.RiskMedium), string(domain.RiskHigh)}
	wantKinds := []string{string(domain.KindFeature), string(domain.KindFreshness), string(domain.KindMaintenance)}

	assertEnum := func(tool, prop string, want []string) {
		t.Helper()
		rawEnum := byName[tool][prop].(map[string]any)["enum"].([]any)
		got := make([]string, len(rawEnum))
		for i, v := range rawEnum {
			got[i] = v.(string)
		}
		if !slices.Equal(got, want) {
			t.Errorf("MCP %s.%s enum = %v, want %v", tool, prop, got, want)
		}
	}

	assertEnum("update_slice", "state", wantStates)
	assertEnum("update_slice", "verdict", wantVerdicts)
	assertEnum("update_slice", "risk", wantRisks)
	assertEnum("create_slice", "kind", wantKinds)
	assertEnum("list_slices", "state", wantStates)
	assertEnum("list_slices", "kind", wantKinds)
	assertEnum("record_run", "verdict", wantVerdicts)
}
