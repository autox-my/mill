# mill: agent instructions

## Project

`mill` is a headless, harness-agnostic Slice Board, Lease Engine, and Run Ledger composing `req` and `intentgate`.

## Architecture & Package Boundaries

- **Dependency Rule:** `internal/domain` must have zero external dependencies (`database/sql`, drivers, CLI frameworks). `internal/store` depends only on `internal/domain` and `database/sql` + `modernc.org/sqlite`. `cmd/mill` is a thin CLI wrapper.
- **Stage 0 (Core):** `internal/domain`, `internal/store`, `cmd/mill`.
- **Stage 1 (Adapters, parallelizable via `/swarm`):** `internal/mcp`, `internal/httpapi`, `internal/ingest`, `internal/observer`.
- **Complexity & Coverage:** Keep function cyclomatic complexity ≤ 10, maintain ≥ 70% test coverage, and write failing tests (Red → Green) before implementation code.
- **Twelve-Factor Config:** Never hardcode DB paths, tokens, or secrets; read `MILL_DB` / flags.

## Requirements (`req`)

- Check `req --version` reports `claim_schema req.claim/4` and `rules_v 9`.
- One obligation per file under `claims/REQ-NNNN.yml`. Never store derived parse/address fields in claim files.
- Run `req canon --fail-on-flag` after editing any claim.
- Run `./scripts/check.sh` before finishing any change; it must end `verdict: GREEN`.
- Never auto-merge and never sign a Baseline: ratification is the human's act.

<!-- intentgate:begin -->
## IntentGate

End every plan with exactly one fenced `intentgate` block. Each criterion is a checkable outcome, and its footprint lists the repo-relative globs it may touch. Use this shape exactly (2-space indents, `footprint` inside each criterion):

```intentgate
criteria:
  - text: "<a checkable outcome>"
    footprint: ["<repo-relative glob>"]
```

Write your plan (ending in that block) to a file, run `intentgate hook antigravity ratify-question <file>`, and ask that exact question with `ask_question`; choosing `Ratify` writes the intent lock.
<!-- intentgate:end -->

## mill Craft & Standards

`mill` exists to deliver **Truth**, **Authority**, and **Restraint**—a shop-floor dispatch board for shared AI software factories where Git stays the sole ratification authority.

### Before Editing
1. Read `PRODUCT.md` and `DESIGN.md`. Never invent ad-hoc styles, generic SaaS clutter, or patterns banned in `DESIGN.md`.
2. Keep all code, UI, CLI, and `README.md` self-hostable and harness-agnostic (zero hardcoded owner names, personal hostnames, or homelab IPs outside `deploy/proxmox/`); never mutate `claims/` or ratify `.intent/` locks from the UI.

### Post-Build Editor Gate (Refuse to Confuse "Done" with "Good")
Before finishing any task:
- **Build & Tests:** Run `npm --prefix web run build` (when editing `web/`), `go test ./...`, `go vet ./...`, `gofmt -l .`, and `./scripts/check.sh` (`verdict: GREEN`).
- **Craft Check:** Verify cross-layer enum parity (`internal/domain/slice.go` ↔ `web/src/types/mill.ts`), honest empty/filtered/offline/401/capped states, zero leaked personalia, `:focus-visible` + poll focus preservation, and zero horizontal overflow at 1024px.
- **Be Empirical (Prove Every Slice):** Never claim a slice/task is done from static inspection, build success, or partial greps alone—prove it empirically against the real runtime surface before reporting completion:
  - **UI / Web changes:** Exercise the actual rendered page (local `mill serve` and/or live URL) in a headless browser, verify HTTP 200 + MIME types on HTML and every JS/CSS asset, confirm zero unexpected console/network errors, and visually inspect a screenshot (including edge cases like long branches/notes and red runs).
  - **API / CLI / Webhook / MCP changes:** Execute the real binary/endpoint end-to-end against realistic payloads and verify exact status codes, headers, and persisted state.
  - **Deploys:** Verify the live endpoint responds end-to-end after restart (never just `systemctl is-active` or HTML grep). When asked to ship or deploy `mill`, push `main` and run `bash deploy/proxmox/deploy.sh` (see `deploy/proxmox/README.md`).
