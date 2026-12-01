# Design Brief & Plan: Ratification-First Console Redesign (`internal/webui/static/`)

## 1. Job & Audience
- **Users:** Small engineering team sharing one `mill` server across multiple developers and CI/agent harnesses (Antigravity, OpenCode, Claude Code, DeepSeek Harness, GitHub/Forgejo Actions), viewing either the live `mill serve` dashboard or the embedded MCP App snapshot (`BoardAppHTML`).
- **Visitor Mode:** **Operate** — fast scanning, exception triage, and confident human ratification handoff back to Git.

## 2. Outcome & Proof
- **Primary Task:** Spot slices waiting for human ratification (prioritized by merge risk) and stalled/expired leases immediately, inspect the slice's verification evidence, and copy the exact Git/CLI command to ratify in Git.
- **Success:** Zero horizontal scroll on 1024–1280px laptops and 800–1000px MCP split panes; `Ready for human` and exception counts are visible above the fold on load; every filter accurately scopes what the user sees.
- **Product Truth:** Governance stays strictly in Git (`req` claims + `intentgate` locks + `./scripts/check.sh`). The UI stays read-only and single-binary embedded (`//go:embed static/*`).

## 3. Selected Direction
- **Visual Authority:** Preserve `mill`'s restrained neutral light/dark palette (`#f6f6f4` / `#111315`), teal accent (`#0f766e` / `#2dd4bf`), semantic red/amber/green status colors, and tabular numerals — no framework or build step added.
- **Structural Thesis (Ratification Queue + Compact Pipeline):**
  - **Board view:** Replace the 6-card KPI strip with a slim, repo-filtered **Exception Bar** (`Ready for human`, `High risk`, `Expired leases`, `Active slices`). Promote **`Ready for human`** to the primary left focal zone (with expired-lease/red alerts surfaced clearly), place **`In progress`** and **`Verify & review`** cleanly beside it in a compact pipeline, and collapse **`Backlog`** and **`Merged`** into expandable/secondary strips below so active work never scrolls off-screen.
  - **Exception-only card signals:** Suppress routine `low risk` and `pending` badges on slice cards so `medium`/`high` risk, `RED`/`UNDECIDABLE` verdicts, and `lease expired` warnings pop immediately.
  - **Hotspots / Telemetry view:** Move cumulative KPIs (`Check pass rate`, `Avg cycle time`, `Total spend`, `Amendments`, `Footprint findings`) into Hotspots above three clearly titled tables (`Hotspot slices`, `Recurring failure patterns` with clickable slice IDs, and `Model & harness telemetry`).
  - **Slice Detail Drawer ("Ratification Brief"):** Lead with a structured Verdict + highlighted Merge Risk callout, clickable `REQ-NNNN` claims & intent-lock metadata, a human-readable run timeline (using `formatDuration()` and clean metric pills instead of raw `duration=42s · req_diff=none` strings), and one-click copyable Git/CLI handoff actions (`Copy git checkout`, `Copy check.sh`, `Copy claim CLI`).

## 4. Scope & Boundaries
- **Target:** `internal/webui/static/index.html`, `internal/webui/static/app.css`, `internal/webui/static/app.js`, and `internal/webui/webui_test.go`.
- **Untouched:** Go HTTP API endpoints, SQLite schema, `req` claims, `intentgate` locks, and read-only governance boundary (no mutating UI actions).
- **Anti-goals:** No frontend build toolchain, no marketing/hero metrics on the Board, no decorative charts/sparklines, no fabricated telemetry.

## 5. States & Ranges
- **Typical:** 1–5 repos, 0–8 `Ready for human` slices, 2–12 `In progress` / `Verify & review` slices, 10–100+ `Backlog` / `Merged` slices.
- **Material States:** Empty board vs. filtered-empty (with `Clear filters` affordance), all-clear ratification queue (`0 ready for human`), high-risk human queue items, expired leases, MCP static snapshot mode, and 800px–1440px viewports.

## 6. Interaction & Layout
- **Hierarchy:** Topbar → Slim repo-filtered Exception Bar (Board) → Two-zone Board (Primary `Ready for human` column + Compact `In progress` / `Verify & review` pipeline) → Collapsible `Backlog` and `Merged` drawers/strips.
- **Operator Ergonomics:** Keep existing keyboard/ARIA tablist and focus preservation; add `Clear filters` when filtered results are empty; fix OS dark-mode `Theme` toggle first-click bug and show current mode; format all durations consistently via `formatDuration()`.

## 7. Constraints & Open Decisions
- **Binding Constraints:** Zero-build-step vanilla HTML/CSS/ES module JS embedded via `//go:embed`; existing `TestWebUI_*` contract assertions (`kpi-cycle-time`, `kpi-spend`, `telemetry-tbody`, etc.) must remain green or be updated cleanly with TDD.
- **Open for Later:** Interactive write actions (claim/release from UI) remain out of scope for this pass.

```intentgate
criteria:
  - text: "Board promotes Ready for human as the primary focal zone alongside In progress and Verify & review, with Backlog and Merged collapsed/secondary and no horizontal overflow at 1024px"
    footprint: ["internal/webui/static/index.html", "internal/webui/static/app.css", "internal/webui/static/app.js"]
  - text: "Board displays a slim repo-filtered exception bar while cumulative KPIs (pass rate, avg cycle time, total spend, amendments, findings) live in Hotspots with titled tables and clickable pattern slice IDs"
    footprint: ["internal/webui/static/index.html", "internal/webui/static/app.css", "internal/webui/static/app.js"]
  - text: "Slice Detail drawer renders a Ratification Brief with highlighted merge risk, human-readable run timeline durations/metrics, and copyable git checkout / check.sh / claim CLI commands"
    footprint: ["internal/webui/static/index.html", "internal/webui/static/app.css", "internal/webui/static/app.js"]
  - text: "Routine low-risk and pending card pills are suppressed, Theme toggle works on first click in OS dark mode, and go test ./internal/webui/... passes"
    footprint: ["internal/webui/static/app.css", "internal/webui/static/app.js", "internal/webui/webui_test.go"]
```
