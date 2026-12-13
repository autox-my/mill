# Wave 2 Plan: Dashboard Design Principles on `mill` (`S-17`)

**Status:** Proposed — awaiting human ratification (`intentgate lock --from-plan docs/plans/2026-12-13-s17-wave2-dashboard-design-principles.md`)
**References:**
- `wiki/patterns/dashboard-design-principles.md` (6-Point Rubric + Wave 1 `netlens` Pilot Learnings)
- `inbox/proposals/propagate-dashboard-design-principles-mill.md`
- `PRODUCT.md`, `DESIGN.md`, `AGENTS.md`, `.agents/skills/ui-verification/SKILL.md`

---

## 1. Current Web UI Audit (`web/` + `internal/webui`)

| Rubric Dimension | Current State | Gap to Close |
|---|---|---|
| **1. One-Screenshot 3-Question Test** | Board shows 3 lanes (`In progress`, `Verify & review`, `Ready for human` sorted `high` risk first) + triage pills (`ready for human`, `high risk`, `expired leases`, `All`). | Board does **not** answer *"how healthy is the pipeline right now?"*—operators must switch to `Hotspots` for pass rate. No 1-line takeaway + jump-to-next-slice cue. |
| **2. Radical Restraint & Cut List** | Cards are clean, flat hairline-divided layout, collapsible `Backlog`/`Merged`. | `SliceCard` joins all `claims` onto the card face (can bloat/truncate noisily); `Hotspots` computes pass rate client-side; `PRODUCT.md`/`DESIGN.md` still reference legacy `internal/webui/static/`. |
| **3. Proprietary North-Star Metric** | Only raw all-time `green_runs / judged` computed in `HotspotsView.tsx`. | No single-source backend north-star metric shared across Web UI, CLI (`mill stats`), and MCP (`mill://board`). |
| **4. Domain-Native Visual & Insight + Action** | No visual run-activity strip on Board; no insight-to-action pairing. | Add compact **7-Day Run Heatmap** + 1-line plain-English takeaway + direct jump-to-slice button in a single hairline-divided **Factory Pulse** strip (no decorative hero cards or charting libraries). |
| **5. Rewarding Empty States** | Bare muted `<p>` (`"All clear — nothing waiting"` / `"No active slices"`). | Replace unfiltered zero-queue states with a calm **"Inbox Zero · N slices merged this week"** completion/recap card (preserving honest `"No matching slices (N hidden)"` under active filters and cold-start onboarding when `slices.length === 0`). |
| **6. Contextual Diagnostic Trigger** | `SliceDrawer` shows stacked alerts (`blocked`, `high risk`, `expired lease`) and raw run list. | Add a strictly read-only (`GET /slices/{id}/diagnosis`) inline **"Why did this stall?"** trigger on `RED`, `blocked`, expired-lease, or high-friction slices that expands a deterministic run-ledger friction summary without any persistent chat sidebar. |

---

## 2. Explicit Cut List (Keeping the Main Board Crisp)

- **Move / keep off the main `Board` cards (drill-down only in `SliceDrawer` / `Ledger`):**
  - Verbose run logs, `notes`, and raw `evidence` URLs/paths → remain strictly inside `SliceDrawer` run timeline and `LedgerView`.
  - Secondary metadata (`claims` list beyond a compact count/first claim, `intent_lock`, `branch`, `attempt` count, `tokens_in/out`, `cost_usd`) → keep in `SliceDrawer` / `Hotspots` only; `SliceCard` shows `repo` cleanly without concatenating long `claims` lists onto the card footer.
  - Per-model / per-harness telemetry breakdowns and full failure-pattern tables → stay exclusively in `HotspotsView`.
- **Keep strictly banned:**
  - Decorative multi-card SaaS KPI grids, sparklines, persistent chat sidebars, and any UI mutation of `claims/` or `.intent/` locks.

---

## 3. Proposed `PRODUCT.md` & `DESIGN.md` Updates

- **`PRODUCT.md`:**
  - Document **Clean Pass Rate (7d)** (`FactoryPulse`) as `mill`'s single-source north-star health metric shared across Web UI, `mill stats`, and MCP.
  - Document the compact **7-Day Run Heatmap**, **Inbox Zero** weekly recap card, and read-only `GET /slices/{id}/diagnosis` contextual diagnostic endpoint.
  - Update the stale reference from `internal/webui/static/` vanilla JS to the embedded `web/` → `internal/webui/dist/` bundle.
- **`DESIGN.md`:**
  - Clarify Anti-Pattern #3: keep banning decorative hero-metric cards, sparklines, and SaaS bloat, while codifying the single hairline-divided **Factory Pulse** strip (`Clean Pass Rate (7d)` + 7-day heatmap + 1-line takeaway/action) and **Inbox Zero** completion card as approved operational patterns.
  - Document the read-only **"Why did this stall?"** inline diagnostic panel inside `SliceDrawer`.

---

## 4. Domain & HTTP API Contract (Single-Source Backend)

All domain logic lives in pure Go under `internal/domain` (zero external dependencies):

### 4.1 `domain.FactoryPulse` (attached to `domain.StatsSummary` as `pulse`)
```go
type HeatmapBucket struct {
    Date       string `json:"date"`                  // YYYY-MM-DD (UTC)
    Green      int    `json:"green"`
    Red        int    `json:"red"`
    Other      int    `json:"other"`
    Amendments int    `json:"amendments"`
    Findings   int    `json:"findings"`
    TopSliceID string `json:"top_slice_id,omitempty"` // highest-friction/most-active slice that day
}

type FactoryPulse struct {
    WindowDays        int             `json:"window_days"`                    // 7
    CleanPassRate     *float64        `json:"clean_pass_rate,omitempty"`      // 0..100; nil if judged_runs_7d == 0
    CleanGreenRuns7d  int             `json:"clean_green_runs_7d"`            // GREEN with amendments==0 && findings==0
    JudgedRuns7d      int             `json:"judged_runs_7d"`                 // GREEN + RED + UNDECIDABLE in last 7d
    RedRuns7d         int             `json:"red_runs_7d"`
    Merged7d          int             `json:"merged_7d"`
    ActiveInFlight    int             `json:"active_in_flight"`               // claimed, red, green, in_review
    ReadyForHuman     int             `json:"ready_for_human"`
    HighRiskOpen      int             `json:"high_risk_open"`
    Status            string          `json:"status"`                         // healthy | degraded | stalled | idle
    Takeaway          string          `json:"takeaway"`                       // 1-line plain-English summary
    NextActionSliceID string          `json:"next_action_slice_id,omitempty"` // highest-priority slice to open next
    Heatmap7d         []HeatmapBucket `json:"heatmap_7d"`                     // 7 daily buckets oldest -> newest
}
```
- **Clean Pass Rate (7d):** `clean_green_runs_7d / judged_runs_7d * 100` where a clean green run has `verdict == "GREEN" && amendments == 0 && footprint_findings == 0`.
- **Single-source consumers:**
  - `GET /stats` returns `StatsSummary` including `pulse`.
  - `mill stats` CLI prints `clean_pass_7d=XX%` (or `n/a`) and `merged_7d=N` from the same `summary.Pulse`.
  - MCP `mill://board` snapshot includes `stats.pulse` automatically.
  - When a `repo` filter is active in the Web UI, the Factory Pulse strip transparently labels `7d · all repos` (honest scope, zero silent mismatch).

### 4.2 `domain.SliceDiagnosis` (`GET /slices/{id}/diagnosis`, Strictly Read-Only)
```go
type SliceDiagnosis struct {
    SliceID          string   `json:"slice_id"`
    Stalled          bool     `json:"stalled"`
    Summary          string   `json:"summary"`           // 1-line plain-English diagnosis
    Signals          []string `json:"signals"`           // structured friction signals (RED count, amendments, findings, block_reason, expired lease)
    SuggestedAction  string   `json:"suggested_action"`  // concrete read-only/Git next step
    RedRuns          int      `json:"red_runs"`
    TotalAmendments  int      `json:"total_amendments"`
    TotalFindings    int      `json:"total_findings"`
    LastFailurePhase string   `json:"last_failure_phase,omitempty"`
}
```
- Computed deterministically in pure `internal/domain` (`DiagnoseSlice(sl Slice, runs []RunEvent, now time.Time) SliceDiagnosis`).
- Exposed via `GET /slices/{id}/diagnosis` behind existing `authMiddleware` (404 if slice missing, read-only, zero mutations, zero external network/LLM calls).

---

## 5. Atomic Implementation Plan

1. **Commit 1 — Docs (`PRODUCT.md`, `DESIGN.md`):** Ratify Wave 2 rubric alignment, Clean Pass Rate north-star metric, cut list, Inbox Zero empty state, and read-only diagnosis trigger.
2. **Commit 2 — Pure Domain Logic (`internal/domain/pulse.go`, `internal/domain/pulse_test.go`):** Implement `ComputeFactoryPulse` and `DiagnoseSlice` with black-box `package domain_test` unit tests (`>= 70%` coverage, complexity `<= 10`).
3. **Commit 3 — Store, HTTP API, Client, CLI (`internal/store`, `internal/httpapi`, `internal/httpclient`, `cmd/mill`):** Populate `StatsSummary.Pulse` in `Store.Stats`, expose `GET /slices/{id}/diagnosis`, surface `clean_pass_7d` / `merged_7d` in `mill stats`, and add black-box tests in `internal/httpapi` and `internal/store`.
4. **Commit 4 — Embedded Web UI (`web/src/...` + rebuilt `internal/webui/dist/`):**
   - Update `web/src/types/mill.ts` and `web/src/lib/api.ts` (`fetchSliceDiagnosis`).
   - Add compact **FactoryPulseStrip** (Clean Pass Rate 7d, 1-line takeaway + jump button, 7-day Run Heatmap with jump-to-slice) in `BoardView.tsx`.
   - Apply Cut List to `SliceCard` (keep verbose claims/logs in drawer) and replace blank unfiltered `Ready for human` / empty-queue states with **"Inbox Zero · N slices merged this week"** recap card.
   - Add inline **"Why did this stall?"** trigger inside `SliceDrawer.tsx` calling `GET /slices/{id}/diagnosis` (read-only expandable summary).
5. **Empirical Verification & Knowledge Factory Closeout:**
   - Run `npm --prefix web run build` and `./scripts/check.sh` (`verdict: GREEN`).
   - Run `ui-verification` against an isolated temp SQLite DB (`mktemp`) + throwaway `MILL_API_TOKEN` at `1440px` and `390px` across **3 states** (1: normal active board, 2: failing-gate / `RED` high-risk + *"Why did this stall?"* expanded, 3: empty-board / Inbox Zero) with **hard reload between state switches**, zero console/network errors, and visual gut-check.
   - Call `flag_knowledge` to report `mill` adoption on `wiki/patterns/dashboard-design-principles.md` and Wave 2 learnings for `esmicro-dashboard`.

---

```intentgate
criteria:
  - text: "PRODUCT.md and DESIGN.md document Clean Pass Rate (7d), explicit cut list, Inbox Zero empty state, and read-only slice diagnosis"
    footprint: ["PRODUCT.md", "DESIGN.md"]
  - text: "Pure internal/domain logic computes FactoryPulse (Clean Pass Rate 7d, 7d heatmap, takeaway, next action) and SliceDiagnosis with zero external dependencies and >=70% black-box test coverage"
    footprint: ["internal/domain/**"]
  - text: "Store.Stats populates FactoryPulse, GET /slices/{id}/diagnosis serves read-only diagnostics, and mill stats CLI prints the single-source Clean Pass Rate"
    footprint: ["internal/store/**", "internal/httpapi/**", "internal/httpclient/**", "cmd/mill/**"]
  - text: "Embedded Web UI renders FactoryPulseStrip with 7d Run Heatmap, Inbox Zero recap card, cut-list SliceCard, and inline Why did this stall? trigger without breaking read-only invariants or Ready for human risk sorting"
    footprint: ["web/src/**", "internal/webui/dist/**"]
```
