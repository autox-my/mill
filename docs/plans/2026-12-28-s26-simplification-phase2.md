# S-26 Phase 2: Contract-Locked Simplification (Tier A + B + C1 + C2)

## Scope
Execute the human-ratified Tier A, Tier B, and Tier C1–C2 cuts from the `S-26` Phase 1 read-only audit on branch `refactor/s-26-simplification`, keeping the Frozen Correctness Oracle 100% intact (`0` edits to `claims/`, `baselines/`, `scripts/check.sh`, or any `*_test.go`).

## Atomic Commit Plan
1. **Commit 1 (Tier A1–A3):** Remove dead `(*server).isAuthenticated`, delete stale `.impeccable/config.json`, and unexport 4 internal-only Web symbols (`matchesQuickFilter`, `matchesSliceFilter`, `SyncResult`, `LeaseDisplay`).
2. **Commit 2 (Tier B1–B3):** Consolidate 3x duplicated `NormalizeKind` slice filtering into `domain.FilterSlices`, deduplicate MCP `callClaimSlice`/`callRenewLease` + `httpapi.decodeJSON` `MaxBytesError` handling, and decompose `domain.DiagnoseSlice` (`CC ~22 -> <= 10`).
3. **Commit 3 (Tier B4–B5):** Extract `useClipboard`, `useDashboardSync`, and `useUrlFilters` hooks under `web/src/hooks/`, collapsing 4 duplicated copy implementations and slimming `App.tsx`.
4. **Commit 4 (Tier C1–C2):** Remove unused `@radix-ui/react-slot` (`Button.asChild`), unused `SheetTrigger`, unused `--radius-lg`, and replace single-use `@radix-ui/react-collapsible` in `BoardView.tsx` with accessible native `<button aria-expanded>`; rebuild `internal/webui/dist/` and mechanically sync `DESIGN.md` via `node scripts/gen-design-docs.mjs`.

## Verification After Every Commit
- `./scripts/check.sh` (`verdict: GREEN`, `210/210` `-race` tests, `>= 70%` coverage, `gen-design-docs --check` PASS)
- `node scripts/size-report.mjs --binary build/mill-linux-amd64` (binary/JS/CSS size delta)
- After Web commits: `npm --prefix web run build` + `ui-verification` on isolated temp DB
- Before PR: `slice-audit` + `merge-risk`, push `refactor/s-26-simplification`, open GitHub PR with CI `verification-report` + size tracking.

```intentgate
criteria:
  - text: "Tier A1-A3 removes dead isAuthenticated, stale .impeccable/config.json, and 4 internal-only web exports with check.sh GREEN"
    footprint:
      - "docs/plans/2026-12-28-s26-simplification-phase2.md"
      - "internal/httpapi/handler.go"
      - ".impeccable/config.json"
      - "web/src/components/BoardView.tsx"
      - "web/src/lib/api.ts"
      - "web/src/lib/format.ts"
  - text: "Tier B1-B3 consolidates slice-kind filtering into domain.FilterSlices, deduplicates MCP lease & HTTP MaxBytesError helpers, and reduces DiagnoseSlice cyclomatic complexity to <= 10"
    footprint:
      - "internal/domain/slice.go"
      - "internal/domain/pulse.go"
      - "internal/httpapi/handler.go"
      - "internal/mcp/tools.go"
      - "cmd/mill/main.go"
  - text: "Tier B4-B5 extracts useClipboard, useDashboardSync, and useUrlFilters hooks without UI regression"
    footprint:
      - "web/src/hooks/*.ts"
      - "web/src/App.tsx"
      - "web/src/components/BoardView.tsx"
      - "web/src/components/HotspotsView.tsx"
      - "web/src/components/SliceDrawer.tsx"
      - "internal/webui/dist/**"
  - text: "Tier C1-C2 removes unused @radix-ui/react-slot, @radix-ui/react-collapsible, SheetTrigger, and --radius-lg, rebuilds embedded UI, and mechanically syncs DESIGN.md"
    footprint:
      - "web/package.json"
      - "web/package-lock.json"
      - "web/src/components/ui/button.tsx"
      - "web/src/components/ui/sheet.tsx"
      - "web/src/index.css"
      - "web/src/components/BoardView.tsx"
      - "DESIGN.md"
      - "internal/webui/dist/**"
```
