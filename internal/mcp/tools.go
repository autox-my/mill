package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/autox-my/mill/internal/domain"
)

type toolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	call        func(ctx context.Context, raw json.RawMessage) (any, error)
}

type callToolParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type textContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type callToolResult struct {
	Content []textContent `json:"content"`
	IsError bool          `json:"isError,omitempty"`
}

func (s *Server) buildTools() []toolDef {
	validStates := sliceStateNames()
	validVerdicts := []string{
		string(domain.VerdictPending),
		string(domain.VerdictGreen),
		string(domain.VerdictRed),
		string(domain.VerdictUndecidable),
	}
	validRisks := []string{
		string(domain.RiskLow),
		string(domain.RiskMedium),
		string(domain.RiskHigh),
	}
	validKinds := []string{
		string(domain.KindFeature),
		string(domain.KindFreshness),
		string(domain.KindMaintenance),
	}
	return []toolDef{
		{
			Name:        "create_slice",
			Description: "Create a new work slice on the mill board.",
			InputSchema: objectSchema(map[string]any{
				"slice_id":    stringProp("Unique slice identifier (e.g. S-01)"),
				"repo":        stringProp("Repository name (e.g. autox-my/mill)"),
				"title":       stringProp("Short imperative slice title"),
				"kind":        enumStringProp("Optional slice kind (defaults to feature)", validKinds),
				"idempotent":  map[string]any{"type": "boolean", "description": "If true, return the existing slice instead of failing when slice_id already exists"},
				"claims":      stringArrayProp("Optional list of req claim IDs"),
				"needs":       stringArrayProp("Optional list of prerequisite slice IDs that must merge first"),
				"branch":      stringProp("Optional git branch name"),
				"intent_lock": stringProp("Optional intent lock path (e.g. .intent/...)"),
			}, []string{"slice_id", "repo", "title"}),
			call: s.callCreateSlice,
		},
		{
			Name:        "list_slices",
			Description: "List work slices on the mill board, optionally filtered by state or kind.",
			InputSchema: objectSchema(map[string]any{
				"state": enumStringProp("Optional slice state filter", validStates),
				"kind":  enumStringProp("Optional slice kind filter", validKinds),
			}, nil),
			call: s.callListSlices,
		},
		{
			Name:        "claim_slice",
			Description: "Atomically acquire or renew a lease on a slice.",
			InputSchema: objectSchema(map[string]any{
				"slice_id": stringProp("Slice identifier"),
				"owner":    stringProp("Lease owner identifier"),
				"ttl_sec":  intProp("Lease TTL in seconds (defaults to 900)"),
			}, []string{"slice_id", "owner"}),
			call: s.callClaimSlice,
		},
		{
			Name:        "renew_lease",
			Description: "Extend an active lease held by owner.",
			InputSchema: objectSchema(map[string]any{
				"slice_id": stringProp("Slice identifier"),
				"owner":    stringProp("Lease owner identifier"),
				"ttl_sec":  intProp("Lease TTL in seconds (defaults to 900)"),
			}, []string{"slice_id", "owner"}),
			call: s.callRenewLease,
		},
		{
			Name:        "update_slice",
			Description: "Transition a slice to a new lifecycle state and optionally record a verdict or merge risk.",
			InputSchema: objectSchema(map[string]any{
				"slice_id": stringProp("Slice identifier"),
				"state":    enumStringProp("Optional target slice state", validStates),
				"verdict":  enumStringProp("Optional verdict", validVerdicts),
				"risk":     enumStringProp("Optional merge risk; clamped to deterministic floor", validRisks),
			}, []string{"slice_id"}),
			call: s.callUpdateSlice,
		},
		{
			Name:        "claim_next_slice",
			Description: "Atomically claim the oldest ready slice (optionally filtered by repo and kind) whose dependencies are all merged.",
			InputSchema: objectSchema(map[string]any{
				"repo":    stringProp("Optional repository filter"),
				"kind":    enumStringProp("Optional slice kind filter", validKinds),
				"owner":   stringProp("Lease owner identifier"),
				"ttl_sec": intProp("Lease TTL in seconds (defaults to 900)"),
			}, []string{"owner"}),
			call: s.callClaimNextSlice,
		},
		{
			Name:        "set_slice_needs",
			Description: "Set prerequisite slice IDs for a slice (rejects cycles and missing IDs).",
			InputSchema: objectSchema(map[string]any{
				"slice_id": stringProp("Slice identifier"),
				"needs":    stringArrayProp("Prerequisite slice IDs that must merge first"),
			}, []string{"slice_id", "needs"}),
			call: s.callSetSliceNeeds,
		},
		{
			Name:        "block_slice",
			Description: "Release active lease, record a blocker reason, and move slice to ready_for_human.",
			InputSchema: objectSchema(map[string]any{
				"slice_id": stringProp("Slice identifier"),
				"owner":    stringProp("Optional lease owner releasing the slice"),
				"reason":   stringProp("Human-readable blocker reason"),
			}, []string{"slice_id", "reason"}),
			call: s.callBlockSlice,
		},
		{
			Name:        "record_run",
			Description: "Append a run ledger event for an existing slice.",
			InputSchema: objectSchema(map[string]any{
				"slice_id":           stringProp("Slice identifier"),
				"harness":            stringProp("Harness name"),
				"actor":              stringProp("Optional authorizing human/service actor (rendered as harness via actor)"),
				"model":              stringProp("Optional model identifier"),
				"phase":              stringProp("Execution phase"),
				"verdict":            enumStringProp("Run verdict", validVerdicts),
				"duration_sec":       intProp("Run duration in seconds"),
				"tokens_in":          intProp("Optional input tokens consumed"),
				"tokens_out":         intProp("Optional output tokens generated"),
				"cost_usd":           numberProp("Optional run cost in USD"),
				"amendments":         intProp("Number of amendments"),
				"footprint_findings": intProp("Number of footprint findings"),
				"req_diff_direction": stringProp("Optional req diff direction"),
				"notes":              stringProp("Optional run notes"),
				"evidence":           stringArrayProp("Optional list of proof URLs or artifact paths (max 10)"),
			}, []string{"slice_id", "harness", "phase", "verdict"}),
			call: s.callRecordRun,
		},
		{
			Name:        "list_runs",
			Description: "Query historical run ledger events (read-only) with optional watermark, repo, slice, verdict, and friction threshold filters.",
			InputSchema: objectSchema(map[string]any{
				"since":                  stringProp("Optional ISO-8601 / RFC3339 timestamp watermark; returns runs created strictly after this time"),
				"repo":                   stringProp("Optional repository filter (e.g. autox-my/pypals)"),
				"slice_id":               stringProp("Optional slice identifier filter"),
				"verdict":                enumStringProp("Optional run verdict filter", validVerdicts),
				"min_amendments":         intProp("Optional minimum amendments count"),
				"min_footprint_findings": intProp("Optional minimum footprint findings count"),
				"order":                  enumStringProp("Optional chronological ordering (defaults to desc)", []string{"asc", "desc"}),
				"limit":                  intProp("Optional pagination cap (default 100, max 500)"),
			}, nil),
			call: s.callListRuns,
		},
	}
}

func (s *Server) handleToolsCall(ctx context.Context, raw json.RawMessage) (any, *rpcError) {
	var params callToolParams
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, &rpcError{Code: codeInvalidParams, Message: "invalid tools/call params: " + err.Error()}
	}
	if strings.TrimSpace(params.Name) == "" {
		return nil, &rpcError{Code: codeInvalidParams, Message: "tool name is required"}
	}
	def, ok := s.toolMap[params.Name]
	if !ok {
		return nil, &rpcError{Code: codeInvalidParams, Message: fmt.Sprintf("unknown tool: %s", params.Name)}
	}
	out, err := def.call(ctx, params.Arguments)
	if err != nil {
		return mapToolError(err)
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		return nil, &rpcError{Code: codeInternalError, Message: "encode tool output: " + err.Error()}
	}
	return callToolResult{
		Content: []textContent{{Type: "text", Text: string(encoded)}},
	}, nil
}

func mapToolError(err error) (any, *rpcError) {
	var rErr *rpcError
	if errors.As(err, &rErr) {
		return nil, rErr
	}
	if isDomainError(err) {
		return callToolResult{
			Content: []textContent{{Type: "text", Text: err.Error()}},
			IsError: true,
		}, nil
	}
	return nil, &rpcError{Code: codeInternalError, Message: err.Error()}
}

func isDomainError(err error) bool {
	return errors.Is(err, domain.ErrNotFound) ||
		errors.Is(err, domain.ErrAlreadyExists) ||
		errors.Is(err, domain.ErrAlreadyClaimed) ||
		errors.Is(err, domain.ErrNotLeaseOwner) ||
		errors.Is(err, domain.ErrInvalidTransition) ||
		errors.Is(err, domain.ErrInvalidInput) ||
		errors.Is(err, domain.ErrDepsNotMet) ||
		errors.Is(err, domain.ErrNoReadySlice)
}

func (s *Server) callCreateSlice(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		SliceID    string   `json:"slice_id"`
		Repo       string   `json:"repo"`
		Title      string   `json:"title"`
		Kind       string   `json:"kind"`
		Idempotent bool     `json:"idempotent"`
		Claims     []string `json:"claims"`
		Needs      []string `json:"needs"`
		Branch     string   `json:"branch"`
		IntentLock string   `json:"intent_lock"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := requireNonEmpty("slice_id", args.SliceID); err != nil {
		return nil, err
	}
	if err := requireNonEmpty("repo", args.Repo); err != nil {
		return nil, err
	}
	if err := requireNonEmpty("title", args.Title); err != nil {
		return nil, err
	}
	sl := domain.Slice{
		ID:         args.SliceID,
		Repo:       args.Repo,
		Title:      args.Title,
		Kind:       domain.SliceKind(args.Kind),
		Claims:     args.Claims,
		Needs:      args.Needs,
		Branch:     args.Branch,
		IntentLock: args.IntentLock,
	}
	if err := s.store.CreateSlice(ctx, sl); err != nil {
		if args.Idempotent && errors.Is(err, domain.ErrAlreadyExists) {
			return s.store.GetSlice(ctx, args.SliceID)
		}
		return nil, err
	}
	return s.store.GetSlice(ctx, args.SliceID)
}

func (s *Server) callListSlices(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		State string `json:"state"`
		Kind  string `json:"kind"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	var kindFilter domain.SliceKind
	if strings.TrimSpace(args.Kind) != "" {
		norm, err := domain.NormalizeKind(domain.SliceKind(args.Kind))
		if err != nil {
			return nil, err
		}
		kindFilter = norm
	}
	slices, err := s.store.ListSlices(ctx, args.State)
	if err != nil {
		return nil, err
	}
	if kindFilter != "" {
		filtered := make([]domain.Slice, 0, len(slices))
		for _, sl := range slices {
			if sl.Kind == kindFilter {
				filtered = append(filtered, sl)
			}
		}
		slices = filtered
	}
	if slices == nil {
		slices = []domain.Slice{}
	}
	return slices, nil
}

func (s *Server) callClaimSlice(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		SliceID string `json:"slice_id"`
		Owner   string `json:"owner"`
		TTLSec  *int   `json:"ttl_sec"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := requireNonEmpty("slice_id", args.SliceID); err != nil {
		return nil, err
	}
	if err := requireNonEmpty("owner", args.Owner); err != nil {
		return nil, err
	}
	ttl, err := resolveTTL(args.TTLSec)
	if err != nil {
		return nil, err
	}
	return s.store.ClaimSlice(ctx, args.SliceID, args.Owner, ttl, time.Now().UTC())
}

func (s *Server) callRenewLease(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		SliceID string `json:"slice_id"`
		Owner   string `json:"owner"`
		TTLSec  *int   `json:"ttl_sec"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := requireNonEmpty("slice_id", args.SliceID); err != nil {
		return nil, err
	}
	if err := requireNonEmpty("owner", args.Owner); err != nil {
		return nil, err
	}
	ttl, err := resolveTTL(args.TTLSec)
	if err != nil {
		return nil, err
	}
	return s.store.RenewLease(ctx, args.SliceID, args.Owner, ttl, time.Now().UTC())
}

func (s *Server) callUpdateSlice(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		SliceID string `json:"slice_id"`
		State   string `json:"state"`
		Verdict string `json:"verdict"`
		Risk    string `json:"risk"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := requireNonEmpty("slice_id", args.SliceID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(args.State) == "" && strings.TrimSpace(args.Risk) == "" {
		return nil, &rpcError{Code: codeInvalidParams, Message: "missing required argument: state or risk"}
	}
	return s.store.UpdateSliceState(ctx, args.SliceID, domain.SliceState(args.State), domain.Verdict(args.Verdict), domain.RiskLevel(args.Risk), time.Now().UTC())
}

type kindClaimer interface {
	ClaimNextSliceWithKind(ctx context.Context, repo string, kind domain.SliceKind, owner string, ttl time.Duration, now time.Time) (domain.Slice, error)
}

func (s *Server) callClaimNextSlice(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Repo   string `json:"repo"`
		Kind   string `json:"kind"`
		Owner  string `json:"owner"`
		TTLSec *int   `json:"ttl_sec"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := requireNonEmpty("owner", args.Owner); err != nil {
		return nil, err
	}
	ttl, err := resolveTTL(args.TTLSec)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(args.Kind) != "" {
		kc, ok := s.store.(kindClaimer)
		if !ok {
			return nil, fmt.Errorf("%w: store does not support kind filtering", domain.ErrInvalidInput)
		}
		return kc.ClaimNextSliceWithKind(ctx, args.Repo, domain.SliceKind(args.Kind), args.Owner, ttl, time.Now().UTC())
	}
	return s.store.ClaimNextSlice(ctx, args.Repo, args.Owner, ttl, time.Now().UTC())
}

func (s *Server) callSetSliceNeeds(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		SliceID string    `json:"slice_id"`
		Needs   *[]string `json:"needs"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := requireNonEmpty("slice_id", args.SliceID); err != nil {
		return nil, err
	}
	if args.Needs == nil {
		return nil, &rpcError{Code: codeInvalidParams, Message: "missing required argument: needs"}
	}
	return s.store.SetSliceNeeds(ctx, args.SliceID, *args.Needs, time.Now().UTC())
}

func (s *Server) callBlockSlice(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		SliceID string `json:"slice_id"`
		Owner   string `json:"owner"`
		Reason  string `json:"reason"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := requireNonEmpty("slice_id", args.SliceID); err != nil {
		return nil, err
	}
	if err := requireNonEmpty("reason", args.Reason); err != nil {
		return nil, err
	}
	return s.store.BlockSlice(ctx, args.SliceID, args.Owner, args.Reason, time.Now().UTC())
}

func (s *Server) callRecordRun(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		SliceID           string   `json:"slice_id"`
		Harness           string   `json:"harness"`
		Actor             string   `json:"actor"`
		Model             string   `json:"model"`
		Phase             string   `json:"phase"`
		Verdict           string   `json:"verdict"`
		DurationSec       int      `json:"duration_sec"`
		TokensIn          int      `json:"tokens_in"`
		TokensOut         int      `json:"tokens_out"`
		CostUSD           float64  `json:"cost_usd"`
		Amendments        int      `json:"amendments"`
		FootprintFindings int      `json:"footprint_findings"`
		ReqDiffDirection  string   `json:"req_diff_direction"`
		Notes             string   `json:"notes"`
		Evidence          []string `json:"evidence"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := requireNonEmpty("slice_id", args.SliceID); err != nil {
		return nil, err
	}
	if err := requireNonEmpty("harness", args.Harness); err != nil {
		return nil, err
	}
	if err := requireNonEmpty("phase", args.Phase); err != nil {
		return nil, err
	}
	if err := requireNonEmpty("verdict", args.Verdict); err != nil {
		return nil, err
	}
	ev := domain.RunEvent{
		SliceID:           args.SliceID,
		Harness:           args.Harness,
		Actor:             args.Actor,
		Model:             args.Model,
		Phase:             args.Phase,
		Verdict:           domain.Verdict(args.Verdict),
		DurationSec:       args.DurationSec,
		TokensIn:          args.TokensIn,
		TokensOut:         args.TokensOut,
		CostUSD:           args.CostUSD,
		Amendments:        args.Amendments,
		FootprintFindings: args.FootprintFindings,
		ReqDiffDirection:  args.ReqDiffDirection,
		Notes:             args.Notes,
		Evidence:          args.Evidence,
	}
	return s.store.RecordRun(ctx, ev)
}

func (s *Server) callListRuns(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Since                string `json:"since"`
		Repo                 string `json:"repo"`
		SliceID              string `json:"slice_id"`
		Verdict              string `json:"verdict"`
		MinAmendments        int    `json:"min_amendments"`
		MinFootprintFindings int    `json:"min_footprint_findings"`
		Order                string `json:"order"`
		Limit                int    `json:"limit"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	var sincePtr *time.Time
	if rawSince := strings.TrimSpace(args.Since); rawSince != "" {
		t, err := time.Parse(time.RFC3339Nano, rawSince)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid since timestamp %q (expected ISO-8601 / RFC3339)", domain.ErrInvalidInput, rawSince)
		}
		sincePtr = &t
	}
	runs, err := s.store.QueryRuns(ctx, domain.RunFilter{
		Since:                sincePtr,
		Repo:                 args.Repo,
		SliceID:              args.SliceID,
		Verdict:              domain.Verdict(args.Verdict),
		MinAmendments:        args.MinAmendments,
		MinFootprintFindings: args.MinFootprintFindings,
		Order:                args.Order,
		Limit:                args.Limit,
	})
	if err != nil {
		return nil, err
	}
	if runs == nil {
		runs = []domain.RunEvent{}
	}
	return runs, nil
}

func decodeArgs(raw json.RawMessage, dst any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	if err := json.Unmarshal(trimmed, dst); err != nil {
		return &rpcError{Code: codeInvalidParams, Message: "invalid tool arguments: " + err.Error()}
	}
	return nil
}

func requireNonEmpty(field, val string) error {
	if strings.TrimSpace(val) == "" {
		return &rpcError{Code: codeInvalidParams, Message: fmt.Sprintf("missing required argument: %s", field)}
	}
	return nil
}

func resolveTTL(ttlSec *int) (time.Duration, error) {
	if ttlSec == nil {
		return defaultLeaseTTL, nil
	}
	return domain.ValidateTTLSeconds(*ttlSec)
}

func objectSchema(props map[string]any, required []string) map[string]any {
	s := map[string]any{
		"type":       "object",
		"properties": props,
	}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func stringProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

func enumStringProp(desc string, values []string) map[string]any {
	return map[string]any{"type": "string", "description": desc, "enum": values}
}

func sliceStateNames() []string {
	states := domain.ValidStates()
	out := make([]string, len(states))
	for i, s := range states {
		out[i] = string(s)
	}
	return out
}

func intProp(desc string) map[string]any {
	return map[string]any{"type": "integer", "description": desc}
}

func numberProp(desc string) map[string]any {
	return map[string]any{"type": "number", "description": desc}
}

func stringArrayProp(desc string) map[string]any {
	return map[string]any{
		"type":        "array",
		"items":       map[string]any{"type": "string"},
		"description": desc,
	}
}
