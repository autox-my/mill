# S-25 Phase 2 Plan: Harden All 35 Counterexamples & Lock Permanent Regression Suite

- **Slice:** `S-25` (`kind: maintenance`, branch `fix/s-25-counterexample-hardening` stacked on `audit/s-24-counterexample-hunter`)
- **Reference:** Approved Phase 1 report `counterexample_hunter_phase1_report.md` (`S-24` run `#375`: 35/35 counterexamples falsified, 20/20 verified, 0 skips)
- **Frozen Oracle Guarantee:** Zero edits to `claims/`, `baselines/`, `scripts/check.sh`, or any existing `*_test.go` test assertions (`REQ-0001..REQ-0015` remain untouched). All Phase 1 `//go:build counterexample` suites are promoted into permanent regression tests (`0` skips) running in baseline `./scripts/check.sh`.

## Planned Fixes (All 35 Counterexamples)

1. **Domain & Pulse (`internal/domain/slice.go`, `internal/domain/pulse.go`):**
   - **CE-DOM-01 / CE-STO-07 / CE-CLI-01:** Add `ValidateInitialState(state)` (`""`, `spec`, `locked` only; enforced at HTTP ingress while preserving internal Go fixture seeding for `REQ-0013`/`REQ-0015`), reject leading/trailing whitespace and URL path-unsafe characters (`/`, `\`, `..`, `?`, `#`, control chars) in slice IDs, and add `ValidateTTLSeconds(sec)` preventing `int64` duration overflow.
   - **CE-DOM-02:** Only emit `"review high-risk <ID> first"` in `FactoryPulse.Takeaway` when the actual `NextActionSliceID` slice itself has `Risk == RiskHigh`.
   - **CE-DOM-03:** Bound `Merged7d` to `[windowStart, nowUTC]` so future-dated merged slices are excluded consistently with `tallyRunPulse`.
   - **CE-DOM-04 / CE-DOM-05:** Pick `LastFailurePhase` by latest `CreatedAt` (tie-breaking on highest `ID`) regardless of input ordering; never flag terminal `StateMerged` slices as `Stalled: true`.

2. **Store & SQLite Concurrency (`internal/store/sqlite.go`):**
   - **CE-STO-08:** Use `BEGIN IMMEDIATE` for write transactions (via a dedicated `withWriteTx` helper with bounded SQLite busy retry) so multi-handle WAL access (`mill serve` + CLI workers) serializes cleanly without `SQLITE_BUSY` lock-upgrade failures.
   - **CE-STO-01 / CE-STO-02:** Reject `ClaimSlice` on terminal `StateMerged` slices (`ErrInvalidTransition`); when claiming a `StateReadyForHuman` slice, transition it back to `StateClaimed` (clearing `BlockReason`) so `ready_for_human` never holds a live lease.
   - **CE-STO-03:** Reject `BlockSlice` with empty `owner` whenever an active unexpired lease is held (`ErrNotLeaseOwner`).
   - **CE-STO-04:** Reject `UpdateSliceState` advancing a `claimed` slice forward (`green`/`in_review`) when its lease has already expired (`!LeaseExpiresAt.After(nowUTC)` -> `ErrNotLeaseOwner`), while permitting failure/abort transitions (`red`/`spec`) to preserve `diagnosis_test.go`.
   - **CE-STO-05:** Clear `BlockReason` whenever `UpdateSliceState` transitions out of `ready_for_human` (e.g. `ready_for_human -> in_review` or `merged`).
   - **CE-STO-06:** Enforce `UnmetNeeds == 0` before transitioning a slice to `StateMerged` (`ErrDepsNotMet`) and reject `SetSliceNeeds` on terminal `StateMerged` slices.

3. **HTTP API & Client (`internal/httpapi/handler.go`):**
   - **CE-HTTP-01:** Cap `GET /observer/report?limit=N` at `domain.MaxRunLimit` (`500`).
   - **CE-HTTP-02:** Trim `cfg.APIToken` in `NewHandlerWithConfig` so whitespace-only tokens fail safe with `503`.
   - **CE-HTTP-03:** Restrict `mill_session` browser cookie auth to read-only methods (`GET`/`HEAD`) so mutating endpoints require Bearer token or Tailscale Serve identity.
   - **CE-HTTP-04 / CE-HTTP-05:** Return `413 Request Entity Too Large` on `*http.MaxBytesError` and reject trailing non-whitespace tokens after the first JSON value (`dec.Decode(&struct{}{}) != io.EOF`).
   - **CE-HTTP-06:** Validate `ttl_seconds` against `int64` `time.Duration` overflow before multiplying by `time.Second`.
   - **CE-HTTP-07:** Return generic `"internal server error"` on unmapped HTTP 500 errors instead of echoing raw database/filesystem error strings.
   - **CE-HTTP-08:** Reject `POST /slices/claim-next` with `kind` when the underlying `Store` does not implement `kindClaimer` (fail closed instead of silently ignoring `kind`), and enforce `domain.ValidateInitialState(sl.State)` in `handleCreateSlice`.

4. **Webhooks & Ingest (`internal/webhooks/handler.go`, `internal/webhooks/delivery_store.go`, `internal/ingest/ingest.go`):**
   - **CE-WH-01:** Enforce repository match (`strings.EqualFold(repo, sl.Repo)`) on Forgejo PR-merged, push, and CI webhooks whenever repository identity is provided.
   - **CE-WH-02:** Refuse webhook auto-merge on `StateSpec`, `StateLocked`, `StateRed`, blocked slices (`BlockReason != ""`), or slices with unmet dependencies.
   - **CE-WH-03 / CE-WH-04 / CE-ING-01:** Add `ingest.ExtractSliceIDsFromText` (strict uppercase multi-match) for push commit messages, use `ExtractSliceIDFromBranch` (never raw-branch fallback) on PR webhooks so non-slice branches (`fix/typo`) are ignored, and prefer uppercase `ExtractSliceIDFromText` before `ExtractSliceIDFromBranch` in `ResolveSliceID` while keeping `ResolveSliceID("", "main") == "main"` for `REQ-0008`.
   - **CE-WH-05:** Key `webhook_deliveries` by composite `PRIMARY KEY (source, delivery_id)` (with idempotent migration for legacy single-column PK tables) so Forgejo and Pulse delivery IDs never collide.
   - **CE-WH-06:** Add `DeleteDelivery` (or record delivery after transient-error checks / roll back delivery record on 5xx) so a transient store 500 does not poison retries.

5. **SSE Broker, MCP, Observer & Web Types (`internal/events/broker.go`, `internal/mcp/tools.go`, `internal/observer/client.go`, `internal/observer/analyzer.go`, `web/src/types/mill.ts`):**
   - **CE-EVT-01:** Make `(*events.Broker)(nil).Subscribe(...)` nil-safe (return nil replay, closed channel, no-op cancel).
   - **CE-MCP-01 / CE-MCP-02:** Require explicit presence of `needs` (`*[]string`) in `set_slice_needs` (`-32602` if omitted) and validate `ttl_sec` overflow via `domain.ValidateTTLSeconds`.
   - **CE-OBS-01 / CE-OBS-02:** Unquote git-quoted diff paths, strip unified-diff tab timestamps, compare case-insensitively (`strings.ToLower`) in `isProtectedPath` (closing all 3 `REQ-0009` bypasses), and skip blank `SliceID` events before incrementing `TotalEvents` / breakdowns in `observer.AnalyzeWithSlices`.
   - **CE-WEB-01:** Add the missing Go JSON contract fields to `StatsSummary`, `ObserverReport`, and `HotspotSlice` in `web/src/types/mill.ts`, run `node scripts/gen-design-docs.mjs --check`, and rebuild `web/`.

## Verification Plan
- Promote all `internal/*/counterexamples_test.go` files (removing `//go:build counterexample`) into permanent regression tests.
- Run `npm --prefix web run build`, `node scripts/gen-design-docs.mjs --check`, and `./scripts/check.sh` (`verdict: GREEN`, 0 skips, `>= 70%` package coverage).
- Record verification run on `S-25` and file Knowledge Factory flag on `wiki/patterns/adversarial-verification-prompts.md` reporting Wave 2 pilot completion on `mill`.

```intentgate
criteria:
  - text: "All 35 Phase 1 counterexamples are fixed in production code with cyclomatic complexity <= 10 and zero edits to claims/, baselines/, scripts/check.sh, or existing tests"
    footprint:
      - "docs/plans/2026-12-25-s25-counterexample-hunter-phase2.md"
      - "internal/domain/slice.go"
      - "internal/domain/pulse.go"
      - "internal/store/sqlite.go"
      - "internal/httpapi/handler.go"
      - "internal/webhooks/handler.go"
      - "internal/webhooks/delivery_store.go"
      - "internal/ingest/ingest.go"
      - "internal/events/broker.go"
      - "internal/mcp/tools.go"
      - "internal/observer/client.go"
      - "internal/observer/analyzer.go"
      - "web/src/types/mill.ts"
      - "internal/webui/dist/**"
  - text: "All 35 counterexample tests are promoted to permanent regression tests without //go:build counterexample and pass with 0 skips under ./scripts/check.sh (verdict: GREEN)"
    footprint:
      - "internal/*/counterexamples_test.go"
      - "internal/*/verified_invariants_test.go"
```
