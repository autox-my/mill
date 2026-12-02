# mill Design & Engineering Standards

## North Star: The Shop-Floor Dispatch Board

`mill` should feel like **a calm, industrial dispatch board on a well-run shop floor**: crisp, high-signal, exception-first operational clarity where a shared engineering team sees what is waiting for human sign-off, what is stalled, and the exact terminal command to act in Git—with zero decorative fluff.

## Core Values (Tie-Breaker: Truth > Authority > Restraint)

1. **Truth:** Honest states everywhere—empty, filtered-empty, loading, stale, offline, capped, and error states always tell the exact truth.
2. **Authority:** Git (`req`, `intentgate`, `./scripts/check.sh`) is the sole ratification authority; `mill` coordinates leases and hands off inspectable commands cleanly.
3. **Restraint:** Pure-Go single static binary at runtime (React + TypeScript + Tailwind v4 + shadcn/ui + Motion + restrained Magic UI in `web/`, compiled into `internal/webui/dist/` via `//go:embed`), harness-agnostic and self-hostable defaults, quiet surfaces where only exceptions pop.

---

## Visual Token Ladder (`web/src/index.css`)

All colors, typography, and radii live in `:root` custom properties. Never introduce ad-hoc hex colors or generic SaaS gradients.

| Role | Light (`:root`) | Dark (`[data-theme="dark"]` / `prefers-color-scheme`) | Usage |
|---|---|---|---|
| `--bg` | `#f6f6f4` | `#111315` | Page canvas, input surfaces, command rows |
| `--surface` | `#ffffff` | `#181b1e` | Cards, tables, drawer, login card |
| `--surface-subtle` | `#efefe9` | `#1f2327` | Lanes, table headers, secondary controls, chips |
| `--ink` | `#14171a` | `#ecedee` | Primary text and headings |
| `--muted` | `#5a626a` | `#8e969e` | Secondary labels, timestamps, metadata |
| `--border` | `#e0e2e6` | `#262b31` | Structural 1px hairlines |
| `--accent` / `--accent-ink` | `#0f766e` / `#ffffff` | `#2dd4bf` / `#0c1716` | Primary action, focus rings, `Ready for human` lane frame |
| `--green` / `--green-bg` | `#15803d` / `rgba(21,128,61,0.1)` | `#4ade80` / `rgba(74,222,128,0.12)` | `GREEN` verdict |
| `--amber` / `--amber-bg` | `#9a3412` / `rgba(180,83,9,0.12)` | `#fbbf24` / `rgba(251,191,36,0.14)` | `UNDECIDABLE`, `medium` risk, expiring-soon lease (`≤5m`) |
| `--red` / `--red-bg` | `#b91c1c` / `rgba(185,28,28,0.1)` | `#f87171` / `rgba(248,113,113,0.12)` | `RED` verdict, `high` risk, expired lease, sync/auth errors |

### Typography & Motion Rules
- **Tabular numerals:** `font-variant-numeric: tabular-nums` on `body` for all counts, durations, spend, and lease countdowns.
- **Monospace is for data, not costume:** Use `--font-mono` strictly for slice IDs, commands, branches, claims, verdicts, and numeric metrics.
- **Reduced motion:** Respect `@media (prefers-reduced-motion: reduce)` on all transitions.
- **Focus & selection:** Consistent `:focus-visible` (`2px solid var(--accent)`, `2px` offset) on every interactive control; palette-tinted `::selection`.

---

## Cross-Layer Contract & Enum Parity

Producer (`internal/domain/slice.go`) and consumer (`internal/webui/static/app.js`, `internal/httpapi`, `internal/mcp`) must remain in strict parity:

| Domain Type | Allowed Values | UI Mapping |
|---|---|---|
| `SliceState` | `spec`, `locked`, `claimed`, `red`, `green`, `in_review`, `ready_for_human`, `merged` | Primary lanes: `Ready for human` (`ready_for_human`), `In progress` (`claimed`, `red`), `Verify & review` (`green`, `in_review`). Secondary collapsible lanes: `Backlog` (`spec`, `locked`), `Merged` (`merged`). |
| `Verdict` | `pending`, `GREEN`, `RED`, `UNDECIDABLE` | Suppress `pending` pill on cards; render `GREEN` (`--green`), `RED` (`--red`), `UNDECIDABLE` (`--amber`). |
| `RiskLevel` | `low`, `medium`, `high` | Suppress `low risk` pill on cards; render `medium` (`--amber`), `high` (`--red` + full red card border/tint + drawer warning banner). |

### CLI / HTTP / MCP Contract Discipline
- **HTTP Auth:** Bearer token (`Authorization: Bearer <MILL_API_TOKEN>`) or `HttpOnly; SameSite=Strict` `mill_session` cookie. Never conflate network/5xx errors with `401` session expiry.
- **Error payloads & CLI output:** Actionable errors explain *what failed* and *what to check next*. Exit code `0` on success, non-zero on failure. No `fmt.Println` / `console.log` debug leftovers.
- **Portability bar:** Self-hostable open-source defaults everywhere in code, UI, CLI, and `README.md`. Zero hardcoded owner names (`claude@mac`), personal hostnames, or local paths (homelab-specific details stay strictly inside `deploy/proxmox/`).

---

## Explicit Anti-Patterns (Never Ship These)

1. **Never hardcode personal or single-vendor defaults** (`--owner claude@mac`, personal Tailscale domains, or hardcoded local DB paths in code/UI).
2. **Never ship dishonest states** (`"All clear"` when filters hide slices, global KPIs silently ignoring an active repo filter, silent mid-session 401 kickouts, silent `/runs?limit=N` truncation, or live `Date.now()` lease expiry math inside static MCP snapshots).
3. **Never add decorative dashboard bloat** (hero-metric cards on the operational Board, sparklines, one-sided accent bars on rounded boxes, ad-hoc hex colors, or animation on 100+/day keyboard actions).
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
