# mill Craft Roadmap

## 1. Truth: Unify Cross-View Search, Partial-Failure Sync, & Explicit Run Caps
- **Problem:** `#search-input` promises `"ID, repo, verdict, expired…"`, yet `renderLedger()` omits `r.id`, `repo`, and `expired` from its haystack; mid-session `401` silently kicks users to `#login-view` with no explanation; `Promise.all` blocks all views if one endpoint fails; and `/runs?limit=100` / `limit=50` truncate history silently.
- **Upgrade:** Align `renderLedger()`'s search haystack with the placeholder (and scope `#clear-filters-btn` honestly per view), pass a clear `"Session expired. Sign in again to continue."` notice on mid-session 401, switch `refreshAll()` to `Promise.allSettled`, and display compact cap captions (`Showing X of latest 100 runs` / `max 50`).
- **Craft bar:** Searching `#42`, a repo name, or `expired` works consistently in Ledger; a failing `/observer/report` never freezes Board or Ledger; mid-session 401 always explains why the login form appeared; contract tests cover all four invariants.

## 2. Authority: Preserve Keyboard Focus Everywhere & Elevate Anomaly Signals in Hotspots
- **Problem:** 10-second polling only restores focus on Board `.slice-card` and Ledger `.row-btn`, kicking keyboard users out of `#exception-bar`, `#board-secondary` `<summary>`, and Hotspots tables; meanwhile, non-zero `Red` runs, `Amendments`, `Findings`, and low `Green rate` render as flat monochrome numbers in Hotspots.
- **Upgrade:** Extend focus restoration across `#exception-bar`, `#board-secondary`, `#hotspots-tbody`, and `#patterns-tbody` (or skip DOM replacement while text is selected), and highlight non-zero failure/amendment/finding counts using semantic `--red` and `--amber` tokens (darkening light-mode `--amber` to `#9a3412` for ≥4.5:1 WCAG AA contrast).
- **Craft bar:** Keyboard focus never jumps to `<body>` during a 10s poll on any tab; failure anomalies in Hotspots are scannable in <2 seconds; light-mode amber badges clear 4.5:1 contrast.

## 3. Restraint: Unify the Drawer Command Bench & Cold-Start Onboarding
- **Problem:** `Copy branch name` sits orphaned below `#drawer-commands`, branchless slices keep disabled `Copy checkout` styled as `btn-primary` while `Copy claim` stays ghost, and fresh empty instances show bare `"No slices"` / `"No matching run events"` without telling new operators how to populate the board.
- **Upgrade:** Fold `Copy branch` into the unified command shelf, dynamically promote `Copy claim` to `btn-primary` when no branch is recorded (and slice isn't merged), and distinguish cold-start empty states (`No runs recorded yet — run mill run record or CI ingest`) from filtered empty states.
- **Craft bar:** Zero orphaned button rows in `#slice-drawer`; every slice state highlights the single most useful next command; a brand-new `mill serve` instance explains its first command in one calm line.
