# S-24 Phase 1 Plan: Counterexample Hunter (Implicit Invariants Audit)

- **Slice:** `S-24` (`kind: maintenance`, branch `audit/s-24-counterexample-hunter`)
- **Pattern:** Knowledge Factory `wiki/patterns/adversarial-verification-prompts.md` + `wiki/patterns/tri-state-gate-contract.md`
- **Hard Constraint:** Phase 1 is strictly read-only with respect to production code, `claims/`, `baselines/`, `scripts/check.sh`, and existing test files.

## Audit Scope & Target Invariants

1. **Lease Engine & SQLite Concurrency (`internal/store`, `internal/domain`):**
   - Concurrent `ClaimSlice`, `ClaimNextSlice`, `RenewLease`, and `RecordRun` under `-race` on single-handle and multi-handle (`*store.Store`) real SQLite WAL files (`BEGIN DEFERRED` lock-upgrade contention).
   - Terminal/post-work claim prevention (`ClaimSlice` on `merged` / `ready_for_human`), expired-lease/non-owner writes (`UpdateSliceState`, `RecordRun`), empty-owner `BlockSlice` lease eviction, initial-state bypass on `CreateSlice`, untrimmed ID/repo whitespace collisions, TTL boundaries (`<= 0`, `int64` overflow in `ttl_seconds`), and idempotent `CreateSlice` non-mutation.

2. **DAG Dependencies, State Machine & Pulse Math (`internal/domain`, `internal/store`):**
   - Self-loops, 2-node/3-node cycles, missing `needs` IDs, claiming/merging slices with unmet dependencies (`spec`/`red`/`ready_for_human`), adding needs to terminal slices, illegal state transitions, and unblocking without clearing `block_reason`.
   - `ComputeFactoryPulse` / `CleanPassRate` / `DiagnoseSlice` / `ComputeCycleTime`: `freshness` exclusion, `HighRiskOpen` takeaway misattribution on low-risk `ready_for_human` slice, future-timestamp `Merged7d` boundary, `DiagnoseSlice` run-order sensitivity and stale `Stalled: true` on `merged` slices, empty ledger & 0-duration runs.

3. **HTTP API, Auth & Tailscale Instant Auth (`internal/httpapi`, `internal/httpclient`):**
   - `MILL_API_TOKEN` auth boundaries (empty/whitespace token fail-safe, constant-time bearer/cookie checks, `MILL_TAILSCALE_AUTH` loopback enforcement vs spoofing, cookie auth on write routes).
   - Body size limits (`413` vs `400` on >1 MiB), trailing JSON payloads, unbounded `limit` on `GET /observer/report`, `kind` silent drop on minimal `Store`, `int64` TTL overflow, raw internal error leaks, and special-character slice IDs (`..`, `a/b`) across `httpclient` ↔ `httpapi`.

4. **Webhooks & Delivery Idempotency (`internal/webhooks`, `internal/ingest`):**
   - HMAC verification (empty secret, malformed/missing signature, concurrent delivery dedup under `-race`, cross-source `delivery_id` collision, pre-validation delivery poisoning).
   - Cross-repo spoofing (`repo B` merging or recording CI on `repo A`'s slice), `advanceSliceToMerged` state-machine/blocker/dependency bypass, and multi-slice / case-insensitive false-positive extraction (`UTF-8`, non-slice PR branches creating garbage slices).

5. **MCP Server, SSE Broker, Observer & Cross-Layer Parity (`internal/mcp`, `internal/events`, `internal/observer`, `internal/webui`, `web/src/types/mill.ts`):**
   - `events.Broker` slow/disconnected subscribers under `-race`, double-cancel safety, nil-receiver `Subscribe` panic, and missing SSE broadcasts on webhook mutations.
   - MCP JSON-RPC malformed params, `set_slice_needs` omitted `needs` silently wiping dependencies, `ttl_sec` overflow, remote `httpclient` token non-leakage on error.
   - `observer` `isProtectedPath` bypasses (quoted diff paths, tab-delimited timestamps on `.intentgate.yml`, case-variant `CLAIMS/`), `TotalEvents` accounting with blank `SliceID`, cross-layer enum & struct field parity with `web/src/types/mill.ts`, and read-only Web UI guarantee.

## Deliverables

- Black-box `//go:build counterexample` test suites (`internal/*/counterexamples_test.go`) proving every falsified invariant deterministically under `go test -tags counterexample -race -count=1 ./...`.
- Black-box `internal/*/verified_invariants_test.go` suites (0 skips) mechanically verifying invariants that hold under baseline `./scripts/check.sh` (`verdict: GREEN`).
- Ranked Counterexample Report artifact classifying every finding as **Falsified**, **Unverified Assumption (`UNVERIFIABLE`)**, or **Mechanically Verified**.
- Phase 1 verification run recorded on `mill` slice `S-24`, then STOP for human review before any Phase 2 production edits.

```intentgate
criteria:
  - text: "Phase 1 plan document exists with frozen-oracle audit scope and zero production files in footprint"
    footprint: ["docs/plans/2026-12-25-s24-counterexample-hunter-phase1.md"]
  - text: "Failing counterexample tests compile and fail deterministically behind //go:build counterexample under go test -tags counterexample -race -count=1 ./..."
    footprint: ["internal/*/counterexamples_test.go"]
  - text: "Mechanically verified invariant tests pass with 0 skips and baseline ./scripts/check.sh remains verdict: GREEN with zero production or governance file edits"
    footprint: ["internal/*/verified_invariants_test.go"]
```
