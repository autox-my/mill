# Plan: Fix #6 — Handle Forgejo Actions CI webhook events on `POST /webhooks/forgejo`

## Problem
`handleForgejoEvent` in `internal/webhooks/handler.go` ignores every Forgejo webhook event except `pull_request`. In local-merge / push-to-`main` workflows (e.g., `merge: PP-12 ...`), when a Forgejo Actions workflow fails after merge, `mill` never records the `RED` CI run, leaving the merged slice showing `GREEN` on the board and hiding broken `main` builds.

## Design
1. **Multi-prefix slice ID extraction (`internal/ingest/ingest.go`):**
   - Generalize `ExtractSliceIDFromBranch` to match canonical `<PREFIX>-<NUM>` tokens (1–4 letters, e.g. `S-01`, `PP-12`, `ML-04`) instead of only `S-\d+`.
   - Add `ExtractSliceIDFromText(text string) (string, bool)` matching uppercase `[A-Z]{1,4}-\d+` tokens in commit messages / workflow titles (e.g. `merge: PP-12 ...`) without false-matching lowercase tokens like `utf-8` or `sha-256`.
2. **Webhook store contract (`internal/webhooks/handler.go`):**
   - Add `RecordRun(ctx context.Context, ev domain.RunEvent) (domain.RunEvent, error)` to `webhooks.SliceStore` (already implemented by `*store.Store`).
3. **Forgejo CI event routing (`internal/webhooks/handler.go`):**
   - Handle `action_run_failure`, `action_run_recover`, `action_run_success`, `workflow_run` (`action == "completed"`), and commit `status` (`failure`/`error` → `RED`, `success` → `GREEN`; ignore `pending`/in-progress).
   - Parse repo, branch, commit message / run title, run ID, and verdict from the Forgejo payload (sanitizing all untrusted strings).
   - Resolve slice ID from branch first (`ExtractSliceIDFromBranch`), falling back to commit message / run title (`ExtractSliceIDFromText`).
4. **Recording runs & surfacing post-merge / `main` failures:**
   - **Existing slice found:** Record a `ci` run (`Harness: "forgejo-actions"`, `Phase: "ci"`, `Verdict: RED|GREEN`) via `RecordRun` and update `last_verdict` via `UpdateSliceState(ctx, sliceID, "", verdict, "", now)` (keeping `state` unchanged so `merged` slices update their verdict to `RED` without violating terminal transitions). If `verdict == RED` and `sl.State == StateMerged`, also create a deterministic follow-up fix slice (`CI-<hash>`, `StateSpec`, `VerdictRed`, `RiskHigh`, title `[ci-red] <sliceID>: ...`) so post-merge failures surface on the active Board.
   - **No matching slice found on `RED` failure (e.g. direct push to `main`):** Create a deterministic `CI-<hash>` fix slice (`StateSpec`, `VerdictRed`, `RiskHigh`) and record the `RED` CI run against it.
   - **No matching slice found on `GREEN`:** Return `{"status": "ignored"}`.
5. **Tests (TDD Red → Green):**
   - `internal/ingest/ingest_test.go`: multi-prefix branch extraction (`PP-12`) and `ExtractSliceIDFromText` (`merge: PP-12 ...`, ignoring `utf-8`).
   - `internal/webhooks/handler_test.go`: `action_run_failure`, `action_run_success`/`recover`, `workflow_run`, `status`, merged-slice post-merge failure (updates verdict to `RED` + creates follow-up fix slice), unmatched `main` failure (creates `CI-*` slice + records run), and idempotent duplicate delivery handling.

```intentgate
criteria:
  - text: "internal/ingest extracts multi-prefix slice IDs (e.g. PP-12, S-01) from branch names and uppercase commit/title text without false-matching lowercase tokens"
    footprint: ["internal/ingest/ingest.go", "internal/ingest/ingest_test.go"]
  - text: "POST /webhooks/forgejo handles action_run_failure, action_run_recover, action_run_success, workflow_run, and status events, recording CI runs and updating slice verdict"
    footprint: ["internal/webhooks/handler.go", "internal/webhooks/handler_test.go"]
  - text: "Post-merge CI failures on merged slices or unmatched main failures surface a RED high-risk follow-up slice on the board, and go test ./internal/ingest/... ./internal/webhooks/... passes"
    footprint: ["internal/webhooks/handler.go", "internal/webhooks/handler_test.go"]
```
