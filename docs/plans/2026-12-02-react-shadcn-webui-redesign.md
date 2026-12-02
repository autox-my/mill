# Plan: Redesign `mill` Web UI with React + shadcn/ui + Motion + Magic UI + `@ui-sdk/react`

## Architecture & Packaging
- **Frontend source:** `web/` — Vite + React 19 + TypeScript + Tailwind CSS v4 + `shadcn/ui` primitives + `motion` (`motion/react`) + Magic UI (`NumberTicker`, `BorderBeam`) + `@ui-sdk/react` / `@ui-sdk/core` (behavior-driven focus/dismissal/keyboard primitives).
- **Single-binary Go embed:** `npm run build` in `web/` outputs deterministic static assets (`index.html`, `assets/app.css`, `assets/app.js`) into `internal/webui/dist/`.
- **`internal/webui/webui.go`:** Serves `dist/` via `//go:embed dist/*` (`GET /`, `GET /assets/*`) and updates `BoardAppHTML(bootstrap)` to inline the built `assets/app.css` and `assets/app.js` plus escaped `window.__MILL_BOOTSTRAP__` into one self-contained HTML document for MCP App hosts.
- **Zero CI regression:** Committed `internal/webui/dist/` keeps `go build ./cmd/mill`, `go test ./...`, and `.github/workflows/ci.yml` working with pure Go and zero runtime Node dependency.
- **Design docs update:** Update `DESIGN.md` and `AGENTS.md` to document the `web/` → `internal/webui/dist/` build pipeline while preserving **Truth > Authority > Restraint**, the **Shop-Floor Dispatch Board** North Star, the `:root` light/dark token ladder, cross-layer enum parity, and the read-only Git governance boundary.

## Design Engineering & Craft Upgrades (Targeting 32+/40)
Applying `emil-design-eng` + `DESIGN.md` + `docs/CRAFT_ROADMAP.md` + the `26/40` critique backlog:
1. **Truth (P1 fixes):**
   - Fix `<30s` lease rounding: branch on `diffMs <= 0` (`<1m left` in amber for `0 < diffMs < 60000`, `Math.ceil(diffMs / 60000)` otherwise) so card labels and `isLeaseExpired()` never contradict.
   - Explicit run-cap captions: `"Showing latest 100 runs"` on Ledger, `"Latest 100 events · KPIs are all-time"` on Hotspots, `"Showing latest 50 runs"` in Slice Drawer.
   - Honest auth/outage/partial-sync: `Promise.allSettled` with user-facing labels (`KPIs`, `slices`, `runs`, `hotspots`), mid-session `401` expiry message, `#boot-error` retry state, and static MCP snapshot mode disabling live `Date.now()` expiry math.
2. **Focus, Keyboard & A11y (P1 fixes):**
   - React reconciliation preserves keyboard focus across 10s polls on **every** control (exception toggles, collapsible secondary lanes, cards, Ledger rows, Hotspots tables) and returns focus to the triggering card on Sheet close.
   - Surface non-destructive stale/retry notice inside the Slice Drawer when background `syncOpenDrawer` fails instead of swallowing errors.
   - Keyboard shortcuts (`/` search, `1`/`2`/`3` view switch, `r` refresh, `Esc` clear/close) — **zero animation on 100+/day keyboard actions** per `emil-design-eng`.
3. **Industrial Restraint with Motion & Magic UI:**
   - **Motion (`motion/react`):** `MotionConfig reducedMotion="user"`, `layoutId="active-tab"` pill indicator on view tabs, crisp `ease-out` Sheet drawer entrance/exit, subtle `scale(0.97)` tactile press states on buttons.
   - **Magic UI (used strictly with Restraint):** `NumberTicker` on Hotspots KPI numerals (`tabular-nums`) and subtle `BorderBeam` *only* on `high`-risk cards inside the `Ready for human` lane.
4. **Compact 8-Column Ledger & Ratification Drawer (P2 fixes):**
   - Trim Ledger from 11 columns to 8 (`ID`, `Time`, `Slice`, `Harness / Model`, `Phase`, `Verdict`, `Duration`, `Exceptions`, `Notes` — or 8 crisp columns with `Time` + stacked `Harness/Model` + unified `Exceptions` badges and muted `—` for zeros) + 1-click `Exceptions only` toggle.
   - Dynamic Drawer primary CTA: `Copy checkout` (or `git fetch && git checkout <branch> && ./scripts/check.sh` for `ready_for_human`), automatically promoting `Copy claim` to primary when no branch exists (and slice isn't merged), with inline POSIX-safe `--owner "$USER"` commands and range-selection fallback on clipboard failure.
   - `?` Help Popover (`shadcn/ui Popover`) defining `req`/`intentgate`/`mill` terms (`Amendments`, `Footprint findings`, `Req diff`, `Intent lock`, `UNDECIDABLE`) and keyboard shortcuts, plus a calm 1-line `mill slice create` onboarding hint on an empty 0-slice board.

```intentgate
criteria:
  - text: "web/ Vite + React + TypeScript + Tailwind v4 app uses shadcn/ui, @ui-sdk/react, motion, and restrained Magic UI components and builds cleanly into internal/webui/dist/"
    footprint: ["web/**", "internal/webui/dist/**"]
  - text: "internal/webui/webui.go embeds dist/ and BoardAppHTML inlines built CSS/JS + escaped bootstrap JSON cleanly, with updated Go tests passing"
    footprint: ["internal/webui/webui.go", "internal/webui/webui_test.go"]
  - text: "Redesigned UI resolves all 4 remaining 26/40 critique issues (<30s lease rounding, explicit run-cap notices, full poll focus preservation, compact timestamped Ledger, dynamic Drawer CTA, and ? help popover)"
    footprint: ["web/**", "internal/webui/dist/**", "internal/webui/webui_test.go"]
  - text: "DESIGN.md and AGENTS.md are updated to reflect the web/ -> internal/webui/dist/ build step while preserving Truth > Authority > Restraint"
    footprint: ["DESIGN.md", "AGENTS.md"]
```
