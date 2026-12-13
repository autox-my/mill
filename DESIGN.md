# mill Design & Engineering Standards

## North Star: The Shop-Floor Dispatch Board

`mill` should feel like **a calm, industrial dispatch board on a well-run shop floor**: crisp, high-signal, exception-first operational clarity where a shared engineering team sees what is waiting for human sign-off, what is stalled, and the exact terminal command to act in Git—with zero decorative fluff.

## Core Values (Tie-Breaker: Truth > Authority > Restraint)

1. **Truth:** Honest states everywhere—empty, filtered-empty, loading, stale, offline, capped, and error states always tell the exact truth.
2. **Authority:** Git (`req`, `intentgate`, `./scripts/check.sh`) is the sole ratification authority; `mill` coordinates leases and hands off inspectable commands cleanly.
3. **Restraint:** Pure-Go single static binary at runtime (React + TypeScript + Tailwind v4 + shadcn/ui + Motion + restrained Magic UI in `web/`, compiled into `internal/webui/dist/` via `//go:embed`), harness-agnostic and self-hostable defaults, quiet surfaces where only exceptions pop.

---

## Colors (`web/src/index.css` — Soot & Pale Lime)

All colors, typography, and radii live in `:root` custom properties. Never introduce ad-hoc hex colors or generic SaaS gradients. Dark mode uses `#0f0f0f` soot ground with `#dafa9c` pale lime reserved strictly for active focus, live signals, and non-empty ratification alerts (<3% screen area).

| Role | Light (`:root`) | Dark (`[data-theme="dark"]` / `prefers-color-scheme`) | Usage |
|---|---|---|---|
| `--bg` | `#f7f7f5` | `#0f0f0f` | Page canvas, inputs, command rows |
| `--surface` | `#ffffff` | `#171717` | Slice cards, floating modal card, login card |
| `--surface-subtle` | `#f0f0ec` | `#141414` | Subtle badges, hover rows, evidence pills |
| `--ink` | `#111111` | `#f5f5f5` | Primary text and headings |
| `--muted` | `#66666a` | `#8a8a8e` | Secondary labels, timestamps, metadata |
| `--border` | `rgba(17,17,17,0.11)` | `rgba(255,255,255,0.09)` | Structural 1px hairlines |
| `--border-strong` | `rgba(17,17,17,0.22)` | `rgba(255,255,255,0.18)` | Hover/focus hairlines |
| `--accent` / `--accent-ink` | `#2c6e1a` / `#ffffff` | `#dafa9c` / `#0f0f0f` | Primary CTA, focus rings, active tab, non-empty `Ready for human` |
| `--green` / `--green-bg` | `#166534` / `rgba(22,101,52,0.09)` | `#86efac` / `rgba(134,239,172,0.1)` | `GREEN` verdict |
| `--amber` / `--amber-bg` | `#9a3412` / `rgba(154,52,18,0.1)` | `#fcd34d` / `rgba(252,211,77,0.11)` | `UNDECIDABLE`, `medium` risk, blocked slice, expiring lease (`≤5m`) |
| `--red` / `--red-bg` | `#b91c1c` / `rgba(185,28,28,0.09)` | `#fca5a5` / `rgba(252,165,165,0.1)` | `RED` verdict, `high` risk, expired lease, sync/auth errors |

## Typography

- **Sans (`--font-sans`):** `"Geist", -apple-system, BlinkMacSystemFont, "Inter", "Segoe UI", sans-serif` — 13px body, 18px view `<h1>` titles (`-0.02em`), 26px KPI numerals (`-0.03em`).
- **Mono (`--font-mono`):** `"Geist Mono", "JetBrains Mono", ui-monospace, Menlo, monospace` — strictly for data (slice IDs, commands, branches, claims, verdicts, metrics), never as costume.
- **Tabular numerals:** `font-variant-numeric: tabular-nums` on `body` for all counts, durations, spend, and lease countdowns.
- **Heading hierarchy:** Top bar `mill` wordmark is a `<span>`; every primary view (`Board`, `Ledger`, `Hotspots`) owns a single `<h1>` above its `<h2>`/`<h3>` sections.
- **Focus, selection & motion:** `:focus-visible` (`2px solid var(--accent)`, `2px` offset), palette-tinted `::selection`, and `@media (prefers-reduced-motion: reduce)` honored everywhere.

## Components (`web/src/components/`)

- **Primitives (`ui/`):** Radix-backed `Select`, `Popover`, `Sheet` (centered floating Slice Card modal), `Button` (`primary` / `ghost` / `danger`, `4px` radius), `RiskBadge` / `VerdictBadge`, and zero-dep `NumberTicker`.
- **Board (`BoardView.tsx`):** Single unified toolbar row (bordered `ExcPill` triage filters + repo/search), compact hairline-divided **Factory Pulse** strip (single-source **Clean Pass Rate 7d** + 1-line takeaway & next-action jump + **7-Day Run Heatmap**, transparently scoped `7d · all repos` when repo-filtered), hairline-divided 3-column left-to-right Kanban (`In progress` → `Verify & review` → `Ready for human`, highlighted only when non-empty, with a calm **Inbox Zero · N slices merged this week** recap card when clear), and auto-expanding collapsible `Backlog`/`Merged` tabular drawers. `SliceCard` keeps verbose claims, run logs, and raw evidence off the card face (drill-down only).
- **Slice Card (`SliceDrawer.tsx`):** Centered floating modal (`max-w-[740px]`), stacked non-exclusive alert rows (`blocked`, `high risk`, `expired lease`), subtle inline read-only **"Why did this stall?"** diagnostic trigger (`GET /slices/{id}/diagnosis`, zero persistent chat sidebar), icon-led metadata (empty rows hidden), and lease-aware `CommandRow` bench (`Claim` / `Renew` / `Take over`).
- **Ledger & Hotspots (`LedgerView.tsx`, `HotspotsView.tsx`):** Hairline-divided full-width tables (`Exceptions only` toggle on Ledger; KPI band → `Recurring failure patterns` → `Model & harness telemetry` → `Hotspot slices` on Hotspots).

---

## Cross-Layer Contract & Enum Parity

Producer (`internal/domain/slice.go`) and consumer (`internal/webui/static/app.js`, `internal/httpapi`, `internal/mcp`) must remain in strict parity:

| Domain Type | Allowed Values | UI Mapping |
|---|---|---|
| `SliceState` | `spec`, `locked`, `claimed`, `red`, `green`, `in_review`, `ready_for_human`, `merged` | Primary lanes: `Ready for human` (`ready_for_human`), `In progress` (`claimed`, `red`), `Verify & review` (`green`, `in_review`). Secondary collapsible lanes: `Backlog` (`spec`, `locked`), `Merged` (`merged`). |
| `Verdict` | `pending`, `GREEN`, `RED`, `UNDECIDABLE` | Suppress `pending` pill on cards; render `GREEN` (`--green`), `RED` (`--red`), `UNDECIDABLE` (`--amber`). |
| `RiskLevel` | `low`, `medium`, `high` | Suppress `low risk` pill on cards; render `medium` (`--amber`), `high` (`--red` + full red card border/tint + drawer warning banner). |
| `SliceKind` | `feature`, `freshness`, `maintenance` | Default `feature` (suppressed on cards for restraint); render a quiet muted micro-tag (`freshness` / `maintenance`) on non-feature `SliceCard`s and in `SliceDrawer`. |

### CLI / HTTP / MCP Contract Discipline
- **HTTP Auth:** Bearer token (`Authorization: Bearer <MILL_API_TOKEN>`) or `HttpOnly; SameSite=Strict` `mill_session` cookie. Never conflate network/5xx errors with `401` session expiry.
- **Error payloads & CLI output:** Actionable errors explain *what failed* and *what to check next*. Exit code `0` on success, non-zero on failure. No `fmt.Println` / `console.log` debug leftovers.
- **Portability bar:** Self-hostable open-source defaults everywhere in code, UI, CLI, and `README.md`. Zero hardcoded owner names (`claude@mac`), personal hostnames, or local paths (homelab-specific details stay strictly inside `deploy/proxmox/`).

---

## Explicit Anti-Patterns (Never Ship These)

1. **Never hardcode personal or single-vendor defaults** (`--owner claude@mac`, personal Tailscale domains, or hardcoded local DB paths in code/UI).
2. **Never ship dishonest states** (`"All clear"` when filters hide slices, global KPIs silently ignoring an active repo filter, silent mid-session 401 kickouts, silent `/runs?limit=N` truncation, or live `Date.now()` lease expiry math inside static MCP snapshots).
3. **Never add decorative dashboard bloat** (multi-card SaaS KPI grids, sparklines, external charting libraries, persistent chat sidebars, one-sided accent bars on rounded boxes, ad-hoc hex colors, or animation on 100+/day keyboard actions). The single hairline-divided **Factory Pulse** strip (`Clean Pass Rate 7d` + 7-day heatmap + 1-line takeaway) and **Inbox Zero** recap card are the sole approved operational summary elements on the Board.
4. **Never cross the Git governance boundary** (the Web UI must never mutate `claims/`, ratify `.intent/` locks, or bypass `internal/domain` transition rules).
5. **Never hide terminal commands behind blind copy buttons** (show the exact command inline and ensure pasted snippets are valid in POSIX/bash/zsh—e.g. `--owner "$USER"`, never unquoted `<owner>`).

---

## Post-Build Editor Checklist

Before calling any change "done":
- [ ] **Build & Tests:** `npm --prefix web run build`, `go test ./...`, `go vet ./...`, and `gofmt -l .` pass; `./scripts/check.sh` ends `verdict: GREEN`.
- [ ] **Cross-Layer Parity:** Every `SliceState`, `Verdict`, and `RiskLevel` in `internal/domain/slice.go` is handled explicitly in `app.js` and `app.css`.
- [ ] **Honest States:** Empty, filtered-empty, loading, offline, 401 expiry, capped, and static MCP snapshot states all tell the truth.
- [ ] **Portability:** Zero personal hostnames, IPs, container IDs, or hardcoded owner names leaked outside `deploy/proxmox/`.
- [ ] **Accessibility & Layout:** `:focus-visible` on every interactive control, focus preserved across 10s polls, no horizontal overflow at 1024px, and `tabular-nums` on dynamic metrics.
