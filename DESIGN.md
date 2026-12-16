# mill Design & Engineering Standards

> **Rule Levels (RFC 2119):** **MUST** = mandatory requirement (failing it blocks merge); **MUST-NOT** = absolute prohibition; **SHOULD** = default standard unless a documented exception applies.

## North Star: The Shop-Floor Dispatch Board

`mill` is **a calm, industrial dispatch board on a well-run shop floor**: crisp, high-signal, exception-first operational clarity where a shared engineering team sees what is waiting for human sign-off, what is stalled, and the exact terminal command to act in Git—with zero decorative fluff.

## Core Values (Tie-Breaker: Truth > Authority > Restraint)

1. **Truth:** Every view **MUST** render honest states—empty, filtered-empty, loading, stale, offline, capped, and `401` vs `5xx` error states **MUST** tell the exact truth.
2. **Authority:** Git (`req`, `intentgate`, `./scripts/check.sh`) **MUST** remain the sole ratification authority; `mill` coordinates leases and hands off inspectable terminal commands.
3. **Restraint:** `mill` **MUST** remain a pure-Go single static binary at runtime (React + TypeScript + Tailwind v4 + Radix UI primitives in `web/`, compiled into `internal/webui/dist/` via `//go:embed`) with harness-agnostic, self-hostable defaults and quiet surfaces where only exceptions pop.

---

## Design Tokens (`web/src/index.css` — Soot & Pale Lime)

- All colors, typography stacks, and radii **MUST** be defined as CSS custom properties in `web/src/index.css`.
- Components **MUST-NOT** introduce ad-hoc hex colors, raw Tailwind palette classes (`zinc-*`, `slate-*`), or decorative SaaS gradients.
- Dark mode **MUST** keep `:root[data-theme="dark"]` and `@media (prefers-color-scheme: dark) :root:not([data-theme="light"])` byte-for-byte synchronized (enforced by `scripts/gen-design-docs.mjs --check`).
- `--accent` (`#dafa9c` in dark mode, `#2c6e1a` in light mode) **MUST** be reserved for primary CTAs, `:focus-visible` rings, active tabs, live indicators, and non-empty `Ready for human` headers (`< 3%` of viewport area), and **MUST** pair exclusively with `--accent-ink` for `>= 4.5:1` WCAG AA contrast.

<!-- BEGIN GENERATED:TOKENS -->
_Generated from `web/src/index.css` by `node scripts/gen-design-docs.mjs`. Do not edit manually._

| Token | Light (`:root`) | Dark (`[data-theme="dark"]`) |
|---|---|---|
| `--bg` | `#f7f7f5` | `#0f0f0f` |
| `--surface` | `#ffffff` | `#171717` |
| `--surface-subtle` | `#f0f0ec` | `#141414` |
| `--ink` | `#111111` | `#f5f5f5` |
| `--muted` | `#66666a` | `#8a8a8e` |
| `--border` | `rgba(17, 17, 17, 0.11)` | `rgba(255, 255, 255, 0.09)` |
| `--border-strong` | `rgba(17, 17, 17, 0.22)` | `rgba(255, 255, 255, 0.18)` |
| `--accent` | `#2c6e1a` | `#dafa9c` |
| `--accent-ink` | `#ffffff` | `#0f0f0f` |
| `--green` | `#166534` | `#86efac` |
| `--green-bg` | `rgba(22, 101, 52, 0.09)` | `rgba(134, 239, 172, 0.1)` |
| `--red` | `#b91c1c` | `#fca5a5` |
| `--red-bg` | `rgba(185, 28, 28, 0.09)` | `rgba(252, 165, 165, 0.1)` |
| `--amber` | `#9a3412` | `#fcd34d` |
| `--amber-bg` | `rgba(154, 52, 18, 0.1)` | `rgba(252, 211, 77, 0.11)` |
| `--card-top-highlight` | `none` | `inset 0 1px 0 rgba(255, 255, 255, 0.06)` |
| `--overlay-bg` | `rgba(0, 0, 0, 0.6)` | _(inherited)_ |
| `--sheet-shadow` | `0 32px 80px rgba(0, 0, 0, 0.55)` | _(inherited)_ |
| `--font-sans` | `"Geist", -apple-system, BlinkMacSystemFont, "Inter", "Segoe UI", sans-serif` | _(inherited)_ |
| `--font-mono` | `"Geist Mono", "JetBrains Mono", ui-monospace, "SFMono-Regular", Menlo, monospace` | _(inherited)_ |
| `--radius` | `4px` | _(inherited)_ |
| `--radius-md` | `6px` | _(inherited)_ |
| `--radius-lg` | `8px` | _(inherited)_ |
<!-- END GENERATED:TOKENS -->

### Semantic Token Roles

- **Surfaces:** `--bg` (page canvas, inputs, command rows), `--surface` (slice cards, floating modal, popovers), `--surface-subtle` (subtle badges, hover rows, evidence pills).
- **Text & Hairlines:** `--ink` (primary text/headings), `--muted` (secondary labels, timestamps, metadata), `--border` (1px structural hairlines), `--border-strong` (hover/focus hairlines).
- **Status (Never-Hue-Alone):** Semantic colors **MUST** always pair with an explicit text label or icon: `--green`/`--green-bg` (`GREEN` verdict), `--amber`/`--amber-bg` (`UNDECIDABLE`, `medium` risk, blocked slice, expiring lease `<= 5m`), `--red`/`--red-bg` (`RED` verdict, `high` risk, expired lease, sync/auth errors).

---

## Typography, Focus & Motion

- **Sans (`--font-sans`):** Views **MUST** use `var(--font-sans)` for prose and UI chrome (`14px` body, `18px` view `<h1>` at `-0.02em`, `26px` KPI numerals at `-0.03em`).
- **Mono (`--font-mono`):** Views **MUST** use `var(--font-mono)` strictly for data (slice IDs, commands, branches, claims, verdicts, durations, spend, timestamps) and **MUST-NOT** use monospace as decorative prose styling.
- **Tabular Numerals:** `body` **MUST** set `font-variant-numeric: tabular-nums`, and standalone numeric elements (`NumberTicker`, `FactoryPulseStrip`, `HeatmapCell`) **MUST** preserve `tabular-nums` so live updates never cause horizontal jitter.
- **Heading Hierarchy:** The top-bar `mill` wordmark **MUST** be a `<span>`; every primary view (`Board`, `Ledger`, `Hotspots`) **MUST** render exactly one `<h1>` above its `<h2>`/`<h3>` sections.
- **Focus & Motion:** Every interactive control **MUST** expose a `:focus-visible` ring (`2px solid var(--accent)`, `2px` offset). All transitions and animations **MUST** honor `@media (prefers-reduced-motion: reduce)` (`0.01ms` duration, `.high-risk-beam::after` disabled, `NumberTicker` snaps immediately). High-frequency keyboard actions (`1`/`2`/`3`, `/`, `?`, `r`, `Esc`) **MUST** execute with zero transition delay.

---

## UI Primitives (`web/src/components/ui/`)

- Interactive overlays and form controls **MUST** compose the Radix-backed primitives in `web/src/components/ui/` rather than hand-rolling focus traps or custom dropdowns.
- Modifying any exported prop, union type, variant, or default in `web/src/components/ui/*.tsx` or `web/src/types/mill.ts` **MUST** be followed by `node scripts/gen-design-docs.mjs` (enforced by `./scripts/check.sh`).

<!-- BEGIN GENERATED:PROPS -->
_Generated from `web/src/components/ui/*.tsx` and `web/src/types/mill.ts` by `node scripts/gen-design-docs.mjs`. Do not edit manually._

| Primitive | Source | Prop | Type / Allowed Values | Default |
|---|---|---|---|---|
| `VerdictBadge` | `ui/badge.tsx` | `verdict?` | `"pending" \| "GREEN" \| "RED" \| "UNDECIDABLE"` | `"pending"` |
| `VerdictBadge` | `ui/badge.tsx` | `className?` | `string` | — |
| `RiskBadge` | `ui/badge.tsx` | `risk?` | `"low" \| "medium" \| "high"` | `"low"` |
| `RiskBadge` | `ui/badge.tsx` | `className?` | `string` | — |
| `Button` | `ui/button.tsx` | `variant?` | `"primary" \| "ghost" \| "danger" \| "link"` | `"ghost"` |
| `Button` | `ui/button.tsx` | `size?` | `"default" \| "sm" \| "icon"` | `"default"` |
| `Button` | `ui/button.tsx` | `asChild?` | `boolean` | `false` |
| `Button` | `ui/button.tsx` | `...props` | `ButtonHTMLAttributes<HTMLButtonElement>` | — |
| `NumberTicker` | `ui/number-ticker.tsx` | `value` | `number` | — |
| `NumberTicker` | `ui/number-ticker.tsx` | `format?` | `(n: number) => string` | — |
| `NumberTicker` | `ui/number-ticker.tsx` | `className?` | `string` | — |
| `Popover` | `ui/popover.tsx` | `...props` | `Radix PopoverPrimitive.Root` | — |
| `PopoverTrigger` | `ui/popover.tsx` | `...props` | `Radix PopoverPrimitive.Trigger` | — |
| `PopoverContent` | `ui/popover.tsx` | `align?` | `string` | `"end"` |
| `PopoverContent` | `ui/popover.tsx` | `sideOffset?` | `number` | `6` |
| `PopoverContent` | `ui/popover.tsx` | `...props` | `Radix PopoverPrimitive.ContentProps` | — |
| `Select` | `ui/select.tsx` | `...props` | `Radix SelectPrimitive.Root` | — |
| `SelectValue` | `ui/select.tsx` | `...props` | `Radix SelectPrimitive.Value` | — |
| `SelectTrigger` | `ui/select.tsx` | `...props` | `Radix SelectPrimitive.TriggerProps` | — |
| `SelectContent` | `ui/select.tsx` | `position?` | `string` | `"popper"` |
| `SelectContent` | `ui/select.tsx` | `...props` | `Radix SelectPrimitive.ContentProps` | — |
| `SelectItem` | `ui/select.tsx` | `...props` | `Radix SelectPrimitive.ItemProps` | — |
| `Sheet` | `ui/sheet.tsx` | `...props` | `Radix DialogPrimitive.Root` | — |
| `SheetTrigger` | `ui/sheet.tsx` | `...props` | `Radix DialogPrimitive.Trigger` | — |
| `SheetClose` | `ui/sheet.tsx` | `...props` | `Radix DialogPrimitive.Close` | — |
| `SheetTitle` | `ui/sheet.tsx` | `...props` | `Radix DialogPrimitive.Title` | — |
| `SheetDescription` | `ui/sheet.tsx` | `...props` | `Radix DialogPrimitive.Description` | — |
| `SheetContent` | `ui/sheet.tsx` | `...props` | `Radix DialogPrimitive.ContentProps` | — |
<!-- END GENERATED:PROPS -->

### View Composition Contract (`web/src/components/`)

- **Board (`BoardView.tsx`):** **MUST** render a single unified toolbar row (`ExcPill` triage filters + repo/search), the hairline-divided **Factory Pulse** strip (`Clean Pass Rate 7d` + 1-line takeaway & next-action jump + 7-day Run Heatmap, explicitly labeled `7d · all repos` when repo-filtered), the 3-column hairline-divided Kanban (`In progress` -> `Verify & review` -> `Ready for human`, highlighted only when non-empty, with `InboxZeroCard` when clear and unfiltered), and collapsible `Backlog`/`Merged` tabular drawers. `SliceCard` **MUST** omit verbose claims, run logs, and raw evidence (drill-down only).
- **Slice Card (`SliceDrawer.tsx`):** **MUST** render as a centered floating `Sheet` (`max-w-[740px]`), stacked non-exclusive `role="alert"` rows (`blocked`, `high risk`, `expired lease`), a strictly read-only inline *"Why did this stall?"* trigger (`GET /slices/{id}/diagnosis`, zero persistent chat sidebar), icon-led metadata (empty rows omitted), and lease-aware `CommandRow` bench (`Claim` / `Renew` / `Take over`).
- **Ledger & Hotspots (`LedgerView.tsx`, `HotspotsView.tsx`):** **MUST** render hairline-divided full-width tables (`Exceptions only` toggle + explicit cap indicator on Ledger; 6-stat KPI band -> `Recurring failure patterns` -> `Model & harness telemetry` -> `Hotspot slices` on Hotspots).

---

## Cross-Layer Contract & Enum Parity

Producer (`internal/domain/slice.go`) and consumers (`web/src/types/mill.ts`, `internal/httpapi`, `internal/mcp`) **MUST** maintain exact enum parity:

| Domain Type | Allowed Values | Required UI Mapping |
|---|---|---|
| `SliceState` | `spec`, `locked`, `claimed`, `red`, `green`, `in_review`, `ready_for_human`, `merged` | Primary lanes: `In progress` (`claimed`, `red`), `Verify & review` (`green`, `in_review`), `Ready for human` (`ready_for_human`). Secondary collapsible lanes: `Backlog` (`spec`, `locked`), `Merged` (`merged`). |
| `Verdict` | `pending`, `GREEN`, `RED`, `UNDECIDABLE` | **MUST** suppress `pending` pill on `SliceCard`; **MUST** render `GREEN` (`--green`), `RED` (`--red`), `UNDECIDABLE` (`--amber`). |
| `RiskLevel` | `low`, `medium`, `high` | **MUST** suppress `low risk` pill on cards and drawer; **MUST** render `medium` (`--amber`) and `high` (`--red` + full red card border + `.high-risk-beam` in `Ready for human` + drawer alert). |
| `SliceKind` | `feature`, `freshness`, `maintenance` | **MUST** suppress default `feature` tag on cards; **MUST** render a quiet muted micro-tag (`freshness` / `maintenance`) on non-feature `SliceCard`s and in `SliceDrawer`. |

### CLI / HTTP / MCP Contract Discipline

- **HTTP Auth:** Clients **MUST** authenticate via `Authorization: Bearer <MILL_API_TOKEN>`, `HttpOnly; SameSite=Strict` `mill_session` cookie, or Tailscale Serve identity headers. The UI **MUST-NOT** conflate network/5xx errors with `401` session expiry.
- **Errors & Exit Codes:** CLI and HTTP errors **MUST** explain *what failed* and *what to check next*. CLI commands **MUST** exit `0` on success and non-zero on failure. Production code **MUST-NOT** leave `fmt.Println` or `console.log` debug output.
- **Portability:** Code, UI, CLI, and `README.md` **MUST** ship self-hostable defaults and **MUST-NOT** hardcode owner names (`claude@mac`), personal hostnames, container IDs, or local DB paths outside `deploy/proxmox/`.

---

## Forbidden Combinations

Coding agents and reviewers **MUST** reject any diff introducing the following combinations:

| Combination | Level | Reason | Required Alternative |
|---|---|---|---|
| `Button variant="ghost"` or `variant="link"` on destructive/error-recovery actions | `MUST-NOT` | Low-emphasis chrome masks destructive or failure-recovery semantics. | Use `Button variant="danger"`. |
| `Button size="icon"` without `aria-label` | `MUST-NOT` | Screen readers announce an unlabeled button. | Provide an explicit `aria-label` (and `title`) on every icon-only `Button`. |
| `Button disabled` paired with a misleading active CTA or duplicate submit path | `MUST-NOT` | Disabled controls cannot be activated and must reflect exact in-flight status. | Pair `disabled={pending}` with explicit status copy (e.g., `"Signing in…"` / `"updating"`). |
| `VerdictBadge` with `verdict="pending"` on `SliceCard` | `MUST-NOT` | Adds visual noise to unrun slices. | Omit the badge on `SliceCard`; render `No runs yet ·` inside `SliceDrawer`. |
| `RiskBadge` with `risk="low"` on `SliceCard` or `SliceDrawer` | `MUST-NOT` | Violates exception-first restraint. | Render `RiskBadge` only when `risk === "medium" \|\| risk === "high"`. |
| `SliceKind="feature"` micro-tag on `SliceCard` or `SliceDrawer` | `MUST-NOT` | Default kind noise dilutes maintenance/freshness visibility. | Render the muted micro-tag only when `kind !== "feature"`. |
| Nested `<button>` or `<a>` inside clickable `SliceCard` (`<button data-slice-id>`) | `MUST-NOT` | Invalid interactive HTML; breaks keyboard and screen-reader activation. | Keep `SliceCard` a single atomic `<button>`; place actions and links inside `SliceDrawer`. |
| Resting drop `box-shadow` + `border` double-elevation on `SliceCard` | `MUST-NOT` | Creates muddy card chrome and breaks flat industrial surface hierarchy. | Use `1px solid var(--border)` + `--card-top-highlight`; reserve drop shadows for floating overlays (`SheetContent`, `SelectContent`, `PopoverContent`). |
| One-sided accent bars (`border-l-4`) on rounded boxes | `MUST-NOT` | Clashes with hairline-divided dispatch aesthetics. | Use full-perimeter semantic borders (`!border-[var(--red)]`) or horizontal hairlines (`border-b`). |
| Dynamic metrics, durations, spend, or countdowns without `tabular-nums` | `MUST-NOT` | Causes column jitter during live SSE updates and `NumberTicker` ticks. | Inherit `tabular-nums` from `body` and set `tabular-nums` explicitly on numeric readouts. |
| `"All clear"` or `InboxZeroCard` while active filters hide slices in that lane | `MUST-NOT` | Dishonest state; hides actionable work behind a false success message. | Render `No matching slices (N hidden)` whenever `hasFilters && allInLane.length > 0`. |
| White text (`#ffffff`) on `--accent` (`#dafa9c`) in dark mode | `MUST-NOT` | Fails WCAG AA contrast (`< 4.5:1`). | Pair `--accent` exclusively with `--accent-ink` (`#ffffff` light / `#0f0f0f` dark). |
| Live `Date.now()` lease expiry math inside static MCP snapshots (`window.__MILL_BOOTSTRAP__`) | `MUST-NOT` | Produces false expired-lease alarms on frozen snapshots. | Guard expiry math with `isSnapshot` and display static snapshot metadata. |
| Ad-hoc hex colors, `zinc-*`/`slate-*` classes, or decorative gradients | `MUST-NOT` | Causes light/dark theme drift and breaks single-source token control. | Reference `--*` custom properties from `web/src/index.css`. |
| Blind copy buttons that hide the terminal command or emit unquoted `<owner>` | `MUST-NOT` | Violates inspectability and breaks POSIX/bash/zsh copy-paste. | Render the full command inline in `CommandRow` with valid shell quoting (`--owner "$USER"`). |
| UI mutations to `claims/`, `.intent/` ratification, or bypassing `internal/domain` transitions | `MUST-NOT` | Crosses the Git governance boundary. | Keep Web UI strictly read-only; hand off terminal commands via `CommandRow`. |

---

## Keyboard Contract

Every interactive pattern **MUST** satisfy the exact key bindings and focus rules below (verified against `web/src/App.tsx`, `web/src/components/*.tsx`, and Radix UI primitives):

| Pattern / Primitive | Key(s) | Exact Behavior & Focus Rule |
|---|---|---|
| Global shortcuts (`App.tsx`, `phase === "ready"`, no `Sheet` open, focus outside `INPUT`/`TEXTAREA`/`SELECT`) | `/` | Moves focus to `#search-input` on `Board` and `Ledger` (`preventDefault()`); no-op on `Hotspots`. |
| Global shortcuts (`App.tsx`) | `1`, `2`, `3` | Switches active primary view to `Board` (`1`), `Ledger` (`2`), or `Hotspots` (`3`). |
| Global shortcuts (`App.tsx`) | `?` | Toggles `HelpPopover` open/closed (`preventDefault()`). |
| Global shortcuts (`App.tsx`, live mode only) | `r` | Triggers `refreshAll(true)` (ignored when `Meta`/`Ctrl` held) and announces status via `#sr-announcer`. |
| Skip link (`App.tsx`) | `Tab`, `Enter` | First focus stop reveals `Skip to main content`; `Enter` moves focus to `<main id="main-content" tabIndex={-1}>`. |
| Primary view tabs (`role="tablist"`, `App.tsx`) | `ArrowRight`, `ArrowLeft`, `Home`, `End`, `Enter`, `Space`, `Tab` | Roving `tabIndex` (`0` on active tab, `-1` on others); `ArrowRight`/`ArrowLeft` cycle tabs with wrap; `Home`/`End` jump to `Board`/`Hotspots` and focus the target tab; `Tab` enters/exits the tablist. |
| Search input (`#search-input`, `App.tsx`) | `Escape` | Clears `searchQuery` if non-empty; blurs `#search-input` if empty (`preventDefault()`). |
| `Sheet` / `SliceDrawer` (`ui/sheet.tsx`, Radix Dialog) | `Enter`, `Space` (on trigger), `Tab`, `Shift+Tab`, `Escape` | Opening moves focus via `onOpenAutoFocus` to `<SheetTitle tabIndex={-1}>`; `Tab`/`Shift+Tab` trap focus inside `SheetContent`; `Escape` (or `SheetClose` activation) closes the modal and restores focus to the triggering element. |
| `Select` (`ui/select.tsx`, Radix Select, `#repo-filter`) | `Enter`, `Space`, `ArrowDown`, `ArrowUp`, `Home`, `End`, `Escape`, typeahead chars | `Enter`/`Space`/`ArrowDown`/`ArrowUp` on `SelectTrigger` open the listbox; `ArrowDown`/`ArrowUp`/`Home`/`End` and typeahead navigate `SelectItem`s; `Enter`/`Space` commit selection; `Escape` cancels; closing restores focus to `SelectTrigger`. |
| `Popover` (`ui/popover.tsx`, Radix Popover, `HelpPopover`) | `Enter`, `Space`, `Tab`, `Shift+Tab`, `Escape` | `Enter`/`Space` on `PopoverTrigger` (or global `?`) toggle `PopoverContent`; `Tab`/`Shift+Tab` traverse popover contents; `Escape` closes and restores focus to `PopoverTrigger`. |
| `Button` & filter pills (`ui/button.tsx`, `ExcPill`, `Exceptions only`) | `Tab`, `Shift+Tab`, `Enter`, `Space` | Sequential focus order with `:focus-visible` ring; `Enter`/`Space` activate action or toggle `aria-pressed` (`ExcPill` announces updated count via `#sr-announcer`). |
| Secondary drawers (`Backlog` / `Merged`, Radix Collapsible) | `Enter`, `Space`, `Tab`, `Shift+Tab` | `Enter`/`Space` on `Collapsible.Trigger` toggle `aria-expanded`; `Tab`/`Shift+Tab` traverse slice row buttons when open. |
| Board / Ledger / Hotspots tables & live refresh (`App.tsx`) | `Tab`, `Shift+Tab`, `Enter`, `Space` | Interactive slice buttons and proof links follow DOM order; live SSE (`/events`) and 30s fallback polls reconcile by stable keys (`slice.id`, `run.id`, `pattern.key`, `hotspot.slice_id`) so `document.activeElement` is preserved across refreshes. |

---

## Post-Build Editor Checklist

Before marking any UI or contract change `ready_for_human`:
- [ ] **Build, Drift & Gate:** `node scripts/gen-design-docs.mjs --check`, `npm --prefix web run build`, `go test ./...`, `go vet ./...`, `gofmt -l .`, and `./scripts/check.sh` **MUST** pass (`verdict: GREEN`).
- [ ] **Cross-Layer Parity:** Every `SliceState`, `Verdict`, `RiskLevel`, and `SliceKind` in `internal/domain/slice.go` **MUST** match `web/src/types/mill.ts` and be handled explicitly in `web/src/components/`.
- [ ] **Honest States:** Empty, filtered-empty, loading, offline, `401` expiry, capped, and static MCP snapshot states **MUST** all tell the truth.
- [ ] **Portability:** Zero personal hostnames, IPs, container IDs, or hardcoded owner names **MUST** appear outside `deploy/proxmox/`.
- [ ] **Accessibility & Layout:** `:focus-visible` on every interactive control, focus preserved across SSE/30s fallback refreshes, zero horizontal overflow at `1440px` and `390px`, and `tabular-nums` on dynamic metrics **MUST** be empirically verified in a real browser.
