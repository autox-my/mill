# Spec & Plan: Scheduled Multi-Repo Trailing-Edge Freshness Audits (`S-18` / `S-19`)

**Status:** Proposed — awaiting human ratification
**Architectural Boundary:** `mill` remains pure-Go, headless, `< 15 MB` RSS, with zero LLM execution, repo cloning, or linter invocation. Knowledge Factory (`kf`) owns the Platform Version Policy (`wiki/patterns/`) and active-repo metadata (`wiki/projects/*.md`).

---

## 1. Scheduling Design: Option A vs. Option B

| Criterion | Option A: Embedded Cron Loop in `mill serve` | Option B: Stateless `mill` + `kind` + `--idempotent` + External Timer **(Recommended)** |
|---|---|---|
| **Runtime & Complexity** | Adds cron parser, `schedules` table, CRUD API/CLI/MCP, background ticker goroutine, missed-run/timezone edge cases. | Zero background loops, zero cron parsers, zero new tables, zero external deps. Keeps `mill` ~1.7 MB RSS. |
| **Product Positioning** | Drifts toward a heavy workflow orchestrator (explicitly rejected in `PRODUCT.md`). | Preserves `mill` as a lean Slice Board, Lease Engine, and Run Ledger. |
| **Idempotency** | Must track per-schedule cursors in SQLite. | Deterministic period ID (`FRESH-YYYYMM-<repo>`) + `--idempotent` returns the existing slice cleanly (`200 OK` / exit `0`). |
| **Fleet Source of Truth** | Duplicates active-repo list in `mill` DB (drifts from Knowledge Factory). | External timer (systemd/launchd/Antigravity Automation) reads active repos directly from Knowledge Factory (`wiki/projects/*.md`). |

**Recommendation: Option B.** Add only two minimal, orthogonal primitives to `mill`:
1. **`Slice.Kind`** (`feature` default, `freshness`, `maintenance`) — validated in `internal/domain`, persisted via idempotent SQLite column migration (`kind TEXT NOT NULL DEFAULT 'feature'`).
2. **Idempotent slice creation** (`mill slice create --idempotent`, `POST /slices?idempotent=1`, MCP `create_slice` `idempotent: true`) — returns existing slice cleanly instead of `409 Conflict` when `FRESH-YYYYMM-<repo>` already exists for the current period.
3. **Optional `kind` filter** on `ClaimNextSlice` (`--kind freshness`) and `ListSlices` (`?kind=freshness`) so dedicated freshness workers only claim freshness slices without colliding with feature workers.

---

## 2. Run Ledger & Board Integration

- **Run Phase:** Standardize `phase: "freshness"` on `RunEvent` (no schema change needed). Freshness report URL/path goes in `evidence`, structured metrics (`dead_loc`, `stale_deps`, `obsoleted_shims`) in `notes`, and actionable finding count in `footprint_findings`.
- **Protecting `Clean Pass Rate (7d)`:** Update `domain.ComputeFactoryPulse` to exclude `kind == "freshness"` slices and `phase == "freshness"` runs from `Clean Pass Rate (7d)` so audit drift findings never artificially degrade feature-delivery health.
- **Board Restraint:** Suppress `feature` badge completely; render a quiet muted `freshness` tag on `SliceCard` and in `SliceDrawer` only when `kind !== "feature"`. Zero-finding audits auto-close to `merged`, so `Ready for human` only surfaces freshness slices with actionable cleanup PRs.

---

## 3. External Worker Contract

1. **Emit (monthly external timer / Antigravity Automation):**
   ```sh
   mill slice create --id FRESH-202612-mill --repo autox-my/mill --kind freshness \
     --title "Monthly trailing-edge freshness audit (2026-12)" --idempotent
   ```
2. **Claim:** `mill slice claim --next --kind freshness --owner "freshness-worker" --ttl 30m` (or MCP `claim_next_slice` with `kind: "freshness"`).
3. **Audit (external worker):** Load Knowledge Factory Platform Version Policy (`knowledge_search`), run parallel read-only auditors (dead code, obsolete polyfills/shims, stale APIs/deps, Git freshness report), emit cross-repo deprecation flags via `flag_knowledge`.
4. **Record & Handoff:**
   - `record_run` with `phase: "freshness"`, `verdict: "GREEN"` (or `"RED"` on critical EOL/error), `footprint_findings: <N>`, `evidence: ["<report path/URL>"]`, `notes: "dead_loc=... stale_deps=... shims=..."`.
   - **0 findings:** transition `claimed -> green -> merged` (no human interruption).
   - **>0 findings / cleanup PR:** transition `claimed -> green -> ready_for_human` (with appropriate `--risk`).

---

## 4. `PRODUCT.md`, `DESIGN.md`, & Slice Breakdown

- **`S-18` (Domain, Store, API, MCP, CLI, Docs):**
  - Update `PRODUCT.md` & `DESIGN.md` with `SliceKind` enum parity, `--idempotent` recurring slice contract, and `Clean Pass Rate` exclusion of freshness runs.
  - Add `SliceKind` (`feature | freshness | maintenance`) in `internal/domain`, exclude `freshness` from `Clean Pass Rate` in `ComputeFactoryPulse`, add black-box `package domain_test` tests (`>= 70%` coverage).
  - Add SQLite `kind` column migration + idempotent `CreateSlice` + optional `kind` filter in `internal/store`, `internal/httpapi`, `internal/httpclient`, `internal/mcp`, and `cmd/mill`.
- **`S-19` (Web UI quiet `freshness` tag + `ui-verification`):**
  - Add `SliceKind` to `web/src/types/mill.ts`, render quiet muted `freshness` badge on non-feature `SliceCard` / `SliceDrawer`, rebuild `internal/webui/dist/`, and verify via `ui-verification` at `1440px` and `390px`.

---

```intentgate
criteria:
  - text: "PRODUCT.md and DESIGN.md document SliceKind (feature, freshness, maintenance), idempotent slice creation, and Clean Pass Rate exclusion of freshness runs"
    footprint: ["PRODUCT.md", "DESIGN.md"]
  - text: "Pure internal/domain defines SliceKind validation and excludes freshness slices/runs from Clean Pass Rate (7d) with zero external deps and >=70% black-box test coverage"
    footprint: ["internal/domain/**"]
  - text: "Store, HTTP API, HTTP client, MCP, and CLI support kind migration/filtering and idempotent slice creation with >=70% test coverage and check.sh GREEN"
    footprint: ["internal/store/**", "internal/httpapi/**", "internal/httpclient/**", "internal/mcp/**", "cmd/mill/**"]
  - text: "Embedded Web UI renders quiet muted freshness badge on non-feature slices without polluting Clean Pass Rate, verified at 1440px and 390px"
    footprint: ["web/src/**", "internal/webui/dist/**"]
```
