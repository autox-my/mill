# Plan: Fix #5 — Improve `update_slice` MCP schema and transition error messages

## Problem
When agents call `update_slice` (or `list_slices`) via MCP or CLI:
1. `update_slice`'s MCP `inputSchema` for `state` omits an `enum` of valid `SliceState` values.
2. `ErrInvalidTransition` returns `invalid slice state transition: claimed -> merged` without listing the allowed next states from the current state.
3. `ErrInvalidInput` for `unknown state` does not list the valid `SliceState` values.

## Design
1. **`internal/domain/slice.go` (Single source of truth):**
   - Add `ValidStates() []SliceState` returning the 8 lifecycle states in canonical order (`spec`, `locked`, `claimed`, `red`, `green`, `in_review`, `ready_for_human`, `merged`).
   - Add `AllowedTransitions(from SliceState) []SliceState` returning a copy of allowed target states from `from`.
   - Add `UnknownStateError(s SliceState) error` wrapping `ErrInvalidInput` and listing all valid states.
   - Add `InvalidTransitionError(from, to SliceState) error` wrapping `ErrInvalidTransition` and listing allowed target states from `from` (or `none (terminal state)` for `merged`).
   - Use `UnknownStateError` in `ValidateSliceCreate`.
2. **`internal/store/sqlite.go`:**
   - Replace raw `unknown state` and `ErrInvalidTransition` `fmt.Errorf` calls in `ListSlices` and `UpdateSliceState` with `domain.UnknownStateError` and `domain.InvalidTransitionError`.
3. **`internal/mcp/tools.go`:**
   - Add `enumStringProp(desc string, values []string)` helper deriving state enum values from `domain.ValidStates()`.
   - Add `enum` constraints to `state` (in `update_slice` and `list_slices`), `verdict` (in `update_slice` and `record_run`), and `risk` (in `update_slice`).
4. **Tests (TDD Red → Green):**
   - `internal/domain/slice_test.go`, `internal/store/sqlite_test.go`, and `internal/mcp/server_test.go`.

```intentgate
criteria:
  - text: "internal/domain exposes ValidStates, AllowedTransitions, UnknownStateError, and InvalidTransitionError listing valid states and allowed next transitions"
    footprint: ["internal/domain/slice.go", "internal/domain/slice_test.go"]
  - text: "internal/store uses domain.UnknownStateError and domain.InvalidTransitionError in ListSlices and UpdateSliceState"
    footprint: ["internal/store/sqlite.go", "internal/store/sqlite_test.go"]
  - text: "internal/mcp includes enum of all valid states on update_slice and list_slices inputSchema and surfaces actionable transition and unknown-state errors"
    footprint: ["internal/mcp/tools.go", "internal/mcp/server_test.go"]
```
