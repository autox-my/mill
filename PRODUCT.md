# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

A small engineering team sharing one `mill` server across multiple developers and CI harnesses. Team members open the UI to inspect active agent slices, live leases, verification runs, spend, and observer hotspots across shared repositories.

## Product Purpose

`mill` is a headless, harness-agnostic Slice Board, Lease Engine, and Run Ledger for AI software factories, built to compose `req` and `intentgate`. It gives any agent harness (Antigravity, OpenCode, Claude Code, DeepSeek Harness, GitHub/Forgejo Actions) a shared SQLite-backed coordination layer—locally or over HTTPS on a single-binary server—so teams can see what work is claimed, what passed verification, and where failures cluster without coupling to a single agent vendor.

## Core Values

When values conflict, **Truth wins**.

1. **Truth** — *System:* Never silently truncate, swallow errors, mask outages as auth failures, or show global data under a scoped filter. *User experience:* Every status, lease countdown, verdict, count, and error message reflects actual reality so operators can trust the board at a glance.
2. **Authority** — *System:* Deterministic governance (`req` claims, `.intent/` locks, `./scripts/check.sh`) stays strictly in Git; `mill` never mutates claims or auto-ratifies locks. *User experience:* The UI accelerates human sign-off by surfacing high-risk slices and exact, inspectable Git/CLI handoff commands without blurring who owns ratification.
3. **Restraint** — *System:* Single pure-Go static binary (`modernc.org/sqlite`, zero CGO), zero frontend build bloat, and self-hostable defaults with no hardcoded vendor or personal hostnames. *User experience:* Calm, exception-first surfaces where routine states recede and only real interruptions (`ready for human`, `high risk`, `RED`, `expired lease`) demand attention.

## Positioning

Unlike agent-specific dashboards or heavy workflow orchestrators, `mill` is a single pure-Go static binary (`modernc.org/sqlite`, zero CGO) that keeps governance strictly in Git (`req` claims, `intentgate` locks, and `scripts/check.sh`) and coordinates any harness through one lightweight CLI, stdio MCP server (`mill mcp`), HTTP API, and embedded UI.

## Operating Context

- Developers and autonomous agents coordinate work via CLI (`mill slice ...`, `mill run ...`), stdio MCP (`mill mcp`), and CI ingestion (`mill ingest`).
- `mill serve` exposes authenticated JSON APIs (`/slices`, `/slices/{id}/diagnosis`, `/runs`, `/stats`, `/observer/report`) protected by `MILL_API_TOKEN` (`Authorization: Bearer` or `mill_session` `HttpOnly; SameSite=Strict` cookie) or Tailscale Serve identity alongside the embedded Web UI at `GET /`.
- `StatsSummary.Pulse` (`internal/domain`) provides a single-source **Clean Pass Rate (7d)** north-star metric (excluding `freshness` audit runs so maintenance drift detection never pollutes feature-delivery health), 7-day run heatmap, 1-line plain-English takeaway, and next-action slice pointer shared across the Web UI, `mill stats` CLI, and MCP.
- Recurring multi-repo maintenance audits (e.g., `FRESH-YYYYMM-<repo>`) are supported via `Slice.Kind` (`feature`, `freshness`, `maintenance`), idempotent slice creation (`--idempotent` / `POST /slices?idempotent=1`), and optional `kind` filtering on `claim --next` / `list`, while scheduling stays external (systemd/launchd/Automation) so `mill` remains stateless and `< 15 MB` RSS.
- The UI is also packaged into a single self-contained HTML document for MCP App hosts via `BoardAppHTML`.
- Deployments include local SQLite (`.mill/mill.db`) and single-binary Debian LXC instances fronted by Tailscale Serve.

## Capabilities and Constraints

- **Current Web UI:** Read-only React + TypeScript + Tailwind v4 dashboard compiled into `internal/webui/dist/` (`//go:embed dist/*`) with Login, hairline-divided **Factory Pulse** strip (**Clean Pass Rate 7d** + **7-Day Run Heatmap** + next-action jump), 3-lane operational Slice Board with live lease countdowns and **Inbox Zero** weekly recap card, filterable Run Ledger, Slice Detail drawer (with CLI/branch copy actions and read-only *"Why did this stall?"* inline diagnosis), and Observer Hotspots (with 1-click Copy report JSON).
- **Governance boundary:** `mill` never mutates `claims/` or ratifies `.intent/` locks; ratification remains a human act in Git.
- **Architecture boundary:** Pure-Go binary with zero CGO; `internal/domain` has zero external dependencies.
- **Undecided:** Whether the Web UI will add interactive write actions (such as claiming or updating slices) beyond its current read-only scope.

## Evidence on Hand

- Product documentation and CLI/API usage in `README.md`.
- Embedded dashboard implementation in `internal/webui/webui.go` and `internal/webui/static/` (`index.html`, `app.css`, `app.js`).
- Architecture and feature plans in `docs/plans/` and requirements/decisions in `claims/` and `decisions/`.
- Deployment guide in `deploy/proxmox/README.md` and CI workflow in `.github/workflows/ci.yml`.
- **Absences (do not fabricate):** No customer testimonials, user counts, third-party case studies, pricing tiers, or external press/benchmarks exist.

## Product Principles

- **Harness-agnostic by default:** Every workflow and surface works across multiple agent harnesses and CI runners rather than assuming one vendor.
- **Git stays the authority:** `mill` observes, coordinates leases, and records run telemetry; deterministic requirements and intent ratification stay in Git.
- **Operational clarity over ceremony:** Prioritize fast scanning of active slices, lease state, check verdicts, failure hotspots, and spend for a shared engineering team.
- **Lightweight and portable:** Preserve single-binary simplicity and low operational overhead even as web surfaces evolve.
