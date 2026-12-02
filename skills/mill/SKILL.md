---
name: mill
description: >-
  Coordinate software-factory slices, exclusive leases, DAG dependencies,
  verification runs, and empirical evidence through the mill CLI and MCP server.
  Use when claiming work slices, running verification under auto-renewing leases,
  recording empirical proof, blocking for human review, or waiting on CI/merges.
---

# mill — Agent Workflow Skill

`mill` is a headless, harness-agnostic Slice Board, Lease Engine, and Run Ledger composing `req` and `intentgate`.

**Core Values:** **Truth > Authority > Restraint.**
- Never mutate `claims/` or ratify `.intent/` locks without human approval: Git is the sole ratification authority.
- Prove every slice empirically and attach proof URLs or artifact paths via `--evidence`.

## Environment Setup

```bash
export MILL_URL="https://mill.example.ts.net"
export MILL_API_TOKEN="<token>"
export MILL_PROFILE="claude-code"   # or codex / antigravity (formats leases as "<profile> via $USER")
```

## Canonical Loop

### 1. Discover & Claim Next Ready Slice
Atomically claim the oldest unblocked slice (respecting `needs` DAG dependencies):
```bash
mill slice claim --next --repo org/repo --ttl 30m --wait 10m
```
Or claim a specific slice:
```bash
mill slice claim --id S-01 --ttl 30m
```

### 2. Execute Under Auto-Renewing Lease
Run your build/test/verification command with automatic background lease renewal (`ttl/3`) and automatic `GREEN`/`RED` run recording:
```bash
mill slice run --id S-01 --phase verify --evidence https://ci.example/runs/42 -- ./scripts/check.sh
```
Pass `--ready` to advance to `ready_for_human` on exit `0`.

### 3. Record Empirical Proof Manually
```bash
mill run record \
  --slice S-01 --harness "$MILL_PROFILE" --actor "$USER" \
  --phase verify --verdict GREEN --duration 42 \
  --evidence https://ci.example/runs/42 --evidence artifacts/screenshot.png \
  --notes "Verified live HTTP 200 and zero console errors"
```

### 4. Block for Human Decision (Releases Lease Cleanly)
```bash
mill slice block --id S-01 --reason "Need DNS approval before deploying CT 122"
```

### 5. Declare DAG Dependencies & Wait Without Polling
```bash
mill slice needs --id S-02 --needs S-01
mill slice wait --id S-01 --until merged --timeout 30m
mill tail --repo org/repo
```

### 6. MCP Tools (When Connected via `mill mcp`)
- `create_slice` (supports `needs`), `list_slices`, `claim_slice`, `claim_next_slice`, `renew_lease`, `set_slice_needs`, `block_slice`, `update_slice`, `record_run` (supports `actor` + `evidence`), `list_runs`.
