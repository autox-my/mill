// Package domain defines the core slice board, lease, and run ledger types and invariants.
// It has zero external dependencies so outer adapters depend inward on it.
package domain

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"
)

// SliceState represents the lifecycle stage of a work slice.
type SliceState string

const (
	StateSpec          SliceState = "spec"
	StateLocked        SliceState = "locked"
	StateClaimed       SliceState = "claimed"
	StateRed           SliceState = "red"
	StateGreen         SliceState = "green"
	StateInReview      SliceState = "in_review"
	StateReadyForHuman SliceState = "ready_for_human"
	StateMerged        SliceState = "merged"
)

// Verdict represents a machine or review check outcome.
type Verdict string

const (
	VerdictPending     Verdict = "pending"
	VerdictGreen       Verdict = "GREEN"
	VerdictRed         Verdict = "RED"
	VerdictUndecidable Verdict = "UNDECIDABLE"
)

// RiskLevel represents the human-review merge risk of a slice.
type RiskLevel string

const (
	RiskLow    RiskLevel = "low"
	RiskMedium RiskLevel = "medium"
	RiskHigh   RiskLevel = "high"
)

// SliceKind classifies the operational purpose of a work slice.
type SliceKind string

const (
	KindFeature     SliceKind = "feature"
	KindFreshness   SliceKind = "freshness"
	KindMaintenance SliceKind = "maintenance"
)

// ValidKind reports whether k is a recognized slice kind.
func ValidKind(k SliceKind) bool {
	return k == KindFeature || k == KindFreshness || k == KindMaintenance
}

// NormalizeKind trims and validates a slice kind, defaulting empty to KindFeature.
func NormalizeKind(k SliceKind) (SliceKind, error) {
	cleaned := SliceKind(strings.ToLower(strings.TrimSpace(string(k))))
	if cleaned == "" {
		return KindFeature, nil
	}
	if !ValidKind(cleaned) {
		return "", fmt.Errorf("%w: unknown kind %q (valid: feature, freshness, maintenance)", ErrInvalidInput, k)
	}
	return cleaned, nil
}

// FilterSlices filters slices by optional repo and kind (validating kind when non-empty).
// Always returns a non-nil slice so JSON callers serialize empty results as [].
func FilterSlices(slices []Slice, repo, kindRaw string) ([]Slice, error) {
	repoFilter := strings.TrimSpace(repo)
	var kindFilter SliceKind
	if strings.TrimSpace(kindRaw) != "" {
		norm, err := NormalizeKind(SliceKind(kindRaw))
		if err != nil {
			return nil, err
		}
		kindFilter = norm
	}
	out := make([]Slice, 0, len(slices))
	for _, sl := range slices {
		if repoFilter != "" && sl.Repo != repoFilter {
			continue
		}
		if kindFilter != "" && sl.Kind != kindFilter {
			continue
		}
		out = append(out, sl)
	}
	return out, nil
}

var (
	ErrNotFound          = errors.New("not found")
	ErrAlreadyExists     = errors.New("already exists")
	ErrAlreadyClaimed    = errors.New("slice already claimed by active lease")
	ErrNotLeaseOwner     = errors.New("caller does not hold an active lease")
	ErrInvalidTransition = errors.New("invalid slice state transition")
	ErrInvalidInput      = errors.New("invalid input")
	ErrDepsNotMet        = errors.New("slice dependencies not yet merged")
	ErrNoReadySlice      = errors.New("no ready slice available")
)

var allowedTransitions = map[SliceState][]SliceState{
	StateSpec:          {StateLocked, StateClaimed},
	StateLocked:        {StateClaimed},
	StateClaimed:       {StateRed, StateGreen, StateInReview, StateSpec},
	StateRed:           {StateGreen, StateClaimed},
	StateGreen:         {StateInReview, StateRed, StateReadyForHuman, StateMerged},
	StateInReview:      {StateReadyForHuman, StateRed, StateGreen, StateMerged},
	StateReadyForHuman: {StateMerged, StateInReview},
	StateMerged:        {},
}

var validVerdicts = map[Verdict]bool{
	VerdictPending:     true,
	VerdictGreen:       true,
	VerdictRed:         true,
	VerdictUndecidable: true,
}

// Slice is a schema-validated coordination card tracked on the mill board.
type Slice struct {
	ID             string     `json:"id"`
	Repo           string     `json:"repo"`
	Title          string     `json:"title"`
	Kind           SliceKind  `json:"kind,omitempty"`
	Claims         []string   `json:"claims"`
	Needs          []string   `json:"needs,omitempty"`
	IntentLock     string     `json:"intent_lock,omitempty"`
	Branch         string     `json:"branch,omitempty"`
	State          SliceState `json:"state"`
	Owner          string     `json:"owner,omitempty"`
	LeaseExpiresAt *time.Time `json:"lease_expires_at,omitempty"`
	Attempt        int        `json:"attempt"`
	LastVerdict    Verdict    `json:"last_verdict"`
	Risk           RiskLevel  `json:"risk"`
	BlockReason    string     `json:"block_reason,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// RunEvent records a single harness execution or verification outcome for a slice.
type RunEvent struct {
	ID                int64     `json:"id"`
	SliceID           string    `json:"slice_id"`
	Harness           string    `json:"harness"`
	Actor             string    `json:"actor,omitempty"`
	Model             string    `json:"model,omitempty"`
	Phase             string    `json:"phase"`
	Verdict           Verdict   `json:"verdict"`
	DurationSec       int       `json:"duration_sec"`
	TokensIn          int       `json:"tokens_in,omitempty"`
	TokensOut         int       `json:"tokens_out,omitempty"`
	CostUSD           float64   `json:"cost_usd,omitempty"`
	Amendments        int       `json:"amendments"`
	FootprintFindings int       `json:"footprint_findings"`
	ReqDiffDirection  string    `json:"req_diff_direction,omitempty"`
	Notes             string    `json:"notes,omitempty"`
	Evidence          []string  `json:"evidence,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
}

// DefaultRunLimit and MaxRunLimit bound paginated run-ledger queries.
const (
	DefaultRunLimit = 100
	MaxRunLimit     = 500
)

// RunFilter specifies optional read-only filters and deterministic ordering for run-ledger queries.
type RunFilter struct {
	Since                *time.Time
	Repo                 string
	SliceID              string
	Verdict              Verdict
	MinAmendments        int
	MinFootprintFindings int
	Order                string // "asc" or "desc"; defaults to "desc"
	Limit                int    // defaults to DefaultRunLimit (100); capped at MaxRunLimit (500)
}

// NormalizeRunFilter trims, validates, and applies defaults/caps to a RunFilter.
func NormalizeRunFilter(f RunFilter) (RunFilter, error) {
	out := RunFilter{
		Repo:                 strings.TrimSpace(f.Repo),
		SliceID:              strings.TrimSpace(f.SliceID),
		Verdict:              Verdict(strings.TrimSpace(string(f.Verdict))),
		MinAmendments:        f.MinAmendments,
		MinFootprintFindings: f.MinFootprintFindings,
		Order:                strings.ToLower(strings.TrimSpace(f.Order)),
		Limit:                f.Limit,
	}
	if f.Since != nil {
		utc := f.Since.UTC()
		out.Since = &utc
	}
	if out.Verdict != "" && !validVerdicts[out.Verdict] {
		return RunFilter{}, fmt.Errorf("%w: invalid verdict %q (valid: pending, GREEN, RED, UNDECIDABLE)", ErrInvalidInput, out.Verdict)
	}
	if out.MinAmendments < 0 || out.MinFootprintFindings < 0 || out.Limit < 0 {
		return RunFilter{}, fmt.Errorf("%w: min_amendments, min_footprint_findings, and limit must be non-negative", ErrInvalidInput)
	}
	if out.Order == "" {
		out.Order = "desc"
	} else if out.Order != "asc" && out.Order != "desc" {
		return RunFilter{}, fmt.Errorf("%w: invalid order %q (valid: asc, desc)", ErrInvalidInput, f.Order)
	}
	if out.Limit == 0 {
		out.Limit = DefaultRunLimit
	} else if out.Limit > MaxRunLimit {
		out.Limit = MaxRunLimit
	}
	return out, nil
}

// CycleTimeStats summarizes created-to-merged duration across merged slices.
type CycleTimeStats struct {
	MergedCount int     `json:"merged_count"`
	AvgSec      float64 `json:"avg_sec"`
	P50Sec      float64 `json:"p50_sec"`
	MaxSec      int     `json:"max_sec"`
}

// TelemetryBreakdown aggregates run count, green rate, duration, tokens, and spend for a key.
type TelemetryBreakdown struct {
	Key         string  `json:"key"`
	Runs        int     `json:"runs"`
	GreenRuns   int     `json:"green_runs"`
	GreenRate   float64 `json:"green_rate"`
	AvgDurSec   float64 `json:"avg_duration_s"`
	TotalTokens int     `json:"total_tokens"`
	TotalCost   float64 `json:"total_cost_usd"`
}

// StatsSummary aggregates slice counts and run ledger metrics.
type StatsSummary struct {
	TotalSlices         int                  `json:"total_slices"`
	ByState             map[SliceState]int   `json:"by_state"`
	TotalRuns           int                  `json:"total_runs"`
	GreenRuns           int                  `json:"green_runs"`
	RedRuns             int                  `json:"red_runs"`
	TotalAmendments     int                  `json:"total_amendments"`
	TotalFindings       int                  `json:"total_findings"`
	TotalTokensIn       int                  `json:"total_tokens_in"`
	TotalTokensOut      int                  `json:"total_tokens_out"`
	TotalCostUSD        float64              `json:"total_cost_usd"`
	AvgCostPerMergedUSD float64              `json:"avg_cost_per_merged_usd"`
	AvgTokensPerMerged  float64              `json:"avg_tokens_per_merged"`
	CycleTime           CycleTimeStats       `json:"cycle_time"`
	ByModel             []TelemetryBreakdown `json:"by_model,omitempty"`
	ByHarness           []TelemetryBreakdown `json:"by_harness,omitempty"`
	Pulse               FactoryPulse         `json:"pulse"`
}

// ValidState reports whether s is a recognized slice lifecycle state.
func ValidState(s SliceState) bool {
	_, ok := allowedTransitions[s]
	return ok
}

// ValidStates returns all recognized slice lifecycle states in canonical order.
func ValidStates() []SliceState {
	return []SliceState{
		StateSpec,
		StateLocked,
		StateClaimed,
		StateRed,
		StateGreen,
		StateInReview,
		StateReadyForHuman,
		StateMerged,
	}
}

// AllowedTransitions returns a copy of the permitted next states from `from`.
func AllowedTransitions(from SliceState) []SliceState {
	nexts := allowedTransitions[from]
	if len(nexts) == 0 {
		return nil
	}
	out := make([]SliceState, len(nexts))
	copy(out, nexts)
	return out
}

// UnknownStateError returns an ErrInvalidInput error listing all valid slice states.
func UnknownStateError(s SliceState) error {
	return fmt.Errorf("%w: unknown state %q (valid: %s)", ErrInvalidInput, s, joinStates(ValidStates()))
}

// InvalidTransitionError returns an ErrInvalidTransition error naming allowed next states from `from`.
func InvalidTransitionError(from, to SliceState) error {
	nexts := AllowedTransitions(from)
	if len(nexts) == 0 {
		return fmt.Errorf("%w: %s -> %s (allowed from %s: none, terminal state)", ErrInvalidTransition, from, to, from)
	}
	return fmt.Errorf("%w: %s -> %s (allowed from %s: %s)", ErrInvalidTransition, from, to, from, joinStates(nexts))
}

func joinStates(states []SliceState) string {
	parts := make([]string, len(states))
	for i, s := range states {
		parts[i] = string(s)
	}
	return strings.Join(parts, ", ")
}

// ValidTransition reports whether moving from `from` to `to` is permitted.
func ValidTransition(from, to SliceState) bool {
	nexts, ok := allowedTransitions[from]
	if !ok {
		return false
	}
	return slices.Contains(nexts, to)
}

// ValidVerdict reports whether v is a recognized verdict value.
func ValidVerdict(v Verdict) bool {
	return validVerdicts[v]
}

// ValidRisk reports whether r is a recognized merge risk level.
func ValidRisk(r RiskLevel) bool {
	return r == RiskLow || r == RiskMedium || r == RiskHigh
}

// NormalizeRisk returns r when valid, or RiskLow as the default.
func NormalizeRisk(r RiskLevel) RiskLevel {
	if ValidRisk(r) {
		return r
	}
	return RiskLow
}

// RiskRank returns a numeric ordering weight for comparing risk levels.
func RiskRank(r RiskLevel) int {
	switch r {
	case RiskHigh:
		return 3
	case RiskMedium:
		return 2
	default:
		return 1
	}
}

// MaxRisk returns the higher of two risk levels, normalizing unknown values to RiskLow.
func MaxRisk(a, b RiskLevel) RiskLevel {
	na, nb := NormalizeRisk(a), NormalizeRisk(b)
	if RiskRank(nb) > RiskRank(na) {
		return nb
	}
	return na
}

// RunRiskFloor computes the minimum deterministic merge risk implied by a single run event.
func RunRiskFloor(ev RunEvent) RiskLevel {
	dir := strings.ToLower(strings.TrimSpace(ev.ReqDiffDirection))
	if ev.FootprintFindings > 0 || dir == "breaking" || dir == "loosening" {
		return RiskHigh
	}
	if ev.Amendments > 0 || ev.Verdict == VerdictRed || ev.Verdict == VerdictUndecidable {
		return RiskMedium
	}
	return RiskLow
}

// ComputeRiskFloor folds a slice's run history into its highest deterministic risk floor.
func ComputeRiskFloor(runs []RunEvent) RiskLevel {
	floor := RiskLow
	for _, ev := range runs {
		floor = MaxRisk(floor, RunRiskFloor(ev))
	}
	return floor
}

// EffectiveRisk clamps current risk to at least the deterministic floor from runs.
func EffectiveRisk(current RiskLevel, runs []RunEvent) RiskLevel {
	return MaxRisk(current, ComputeRiskFloor(runs))
}

// ValidateSliceID checks that a slice identifier is non-empty, trimmed, and safe for URL/path routing.
func ValidateSliceID(id string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: slice id is required", ErrInvalidInput)
	}
	if strings.TrimSpace(id) != id {
		return fmt.Errorf("%w: slice id must not contain leading or trailing whitespace", ErrInvalidInput)
	}
	if id == "." || id == ".." || strings.Contains(id, "..") || strings.ContainsAny(id, "/\\?#") {
		return fmt.Errorf("%w: slice id %q contains path-unsafe characters", ErrInvalidInput, id)
	}
	for _, r := range id {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%w: slice id must not contain control characters", ErrInvalidInput)
		}
	}
	return nil
}

// ValidateInitialState checks that a slice created via external ingress starts in spec or locked.
func ValidateInitialState(s SliceState) error {
	if s == "" || s == StateSpec || s == StateLocked {
		return nil
	}
	return fmt.Errorf("%w: initial slice state must be spec or locked (got %q)", ErrInvalidInput, s)
}

// ValidateTTLSeconds converts integer seconds to time.Duration while rejecting non-positive or int64-overflowing values.
func ValidateTTLSeconds(ttlSeconds int) (time.Duration, error) {
	const maxTTLSec = int64(math.MaxInt64) / int64(time.Second)
	if ttlSeconds <= 0 || int64(ttlSeconds) > maxTTLSec {
		return 0, fmt.Errorf("%w: ttl_seconds must be between 1 and %d", ErrInvalidInput, maxTTLSec)
	}
	return time.Duration(ttlSeconds) * time.Second, nil
}

// ValidateSliceCreate checks required fields for creating a new slice.
func ValidateSliceCreate(s Slice) error {
	if err := ValidateSliceID(s.ID); err != nil {
		return err
	}
	if strings.TrimSpace(s.Repo) == "" {
		return fmt.Errorf("%w: repo is required", ErrInvalidInput)
	}
	if strings.TrimSpace(s.Title) == "" {
		return fmt.Errorf("%w: title is required", ErrInvalidInput)
	}
	if s.State != "" && !ValidState(s.State) {
		return UnknownStateError(s.State)
	}
	if s.LastVerdict != "" && !ValidVerdict(s.LastVerdict) {
		return fmt.Errorf("%w: unknown verdict %q", ErrInvalidInput, s.LastVerdict)
	}
	if s.Risk != "" && !ValidRisk(s.Risk) {
		return fmt.Errorf("%w: unknown risk %q", ErrInvalidInput, s.Risk)
	}
	if _, err := NormalizeKind(s.Kind); err != nil {
		return err
	}
	return nil
}

// ValidateClaim checks required fields for claiming or renewing a slice lease.
func ValidateClaim(id, owner string, ttl time.Duration) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: slice id is required", ErrInvalidInput)
	}
	if strings.TrimSpace(owner) == "" {
		return fmt.Errorf("%w: owner is required", ErrInvalidInput)
	}
	if ttl <= 0 {
		return fmt.Errorf("%w: ttl must be positive", ErrInvalidInput)
	}
	return nil
}

// ValidateRunEvent checks required fields and non-negative counters on a run event.
func ValidateRunEvent(ev RunEvent) error {
	if strings.TrimSpace(ev.SliceID) == "" {
		return fmt.Errorf("%w: slice_id is required", ErrInvalidInput)
	}
	if strings.TrimSpace(ev.Harness) == "" {
		return fmt.Errorf("%w: harness is required", ErrInvalidInput)
	}
	if strings.TrimSpace(ev.Phase) == "" {
		return fmt.Errorf("%w: phase is required", ErrInvalidInput)
	}
	if !ValidVerdict(ev.Verdict) {
		return fmt.Errorf("%w: invalid verdict %q", ErrInvalidInput, ev.Verdict)
	}
	if ev.DurationSec < 0 || ev.Amendments < 0 || ev.FootprintFindings < 0 || ev.TokensIn < 0 || ev.TokensOut < 0 {
		return fmt.Errorf("%w: counters must be non-negative", ErrInvalidInput)
	}
	if ev.CostUSD < 0 || math.IsNaN(ev.CostUSD) || math.IsInf(ev.CostUSD, 0) {
		return fmt.Errorf("%w: cost_usd must be non-negative and finite", ErrInvalidInput)
	}
	if _, err := ValidateEvidence(ev.Evidence); err != nil {
		return err
	}
	return nil
}

// MaxEvidenceItems bounds the number of evidence links/paths attached to a single run event.
const MaxEvidenceItems = 10

// NormalizeStringList trims and deduplicates a string slice while preserving order.
func NormalizeStringList(items []string) []string {
	seen := make(map[string]bool, len(items))
	var out []string
	for _, raw := range items {
		v := strings.TrimSpace(raw)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

// ValidateEvidence trims, deduplicates, and rejects unsafe URL schemes on evidence links.
func ValidateEvidence(items []string) ([]string, error) {
	cleaned := NormalizeStringList(items)
	if len(cleaned) > MaxEvidenceItems {
		return nil, fmt.Errorf("%w: at most %d evidence items allowed", ErrInvalidInput, MaxEvidenceItems)
	}
	for _, item := range cleaned {
		lower := strings.ToLower(item)
		if strings.HasPrefix(lower, "javascript:") || strings.HasPrefix(lower, "data:") || strings.HasPrefix(lower, "vbscript:") {
			return nil, fmt.Errorf("%w: unsafe evidence scheme in %q", ErrInvalidInput, item)
		}
	}
	return cleaned, nil
}

// ValidateNeeds verifies that sliceID's dependency IDs exist, do not reference self, and introduce no cycles.
func ValidateNeeds(sliceID string, needs []string, all map[string]Slice) error {
	cleaned := NormalizeStringList(needs)
	for _, dep := range cleaned {
		if dep == sliceID {
			return fmt.Errorf("%w: slice %s cannot depend on itself", ErrInvalidInput, sliceID)
		}
		if _, ok := all[dep]; !ok {
			return fmt.Errorf("%w: dependency slice %s", ErrNotFound, dep)
		}
		if hasPathTo(dep, sliceID, all, make(map[string]bool)) {
			return fmt.Errorf("%w: dependency cycle detected between %s and %s", ErrInvalidInput, sliceID, dep)
		}
	}
	return nil
}

func hasPathTo(start, target string, all map[string]Slice, visited map[string]bool) bool {
	if start == target {
		return true
	}
	if visited[start] {
		return false
	}
	visited[start] = true
	sl, ok := all[start]
	if !ok {
		return false
	}
	for _, dep := range sl.Needs {
		if hasPathTo(dep, target, all, visited) {
			return true
		}
	}
	return false
}

// UnmetNeeds returns dependency slice IDs that are not yet in StateMerged.
func UnmetNeeds(sl Slice, all map[string]Slice) []string {
	var unmet []string
	for _, dep := range sl.Needs {
		target, ok := all[dep]
		if !ok || target.State != StateMerged {
			unmet = append(unmet, dep)
		}
	}
	return unmet
}

// CanBlockFrom reports whether a slice in state can be explicitly blocked for human attention.
func CanBlockFrom(state SliceState) bool {
	switch state {
	case StateClaimed, StateRed, StateGreen, StateInReview, StateReadyForHuman:
		return true
	default:
		return false
	}
}

// FormatDelegatedOwner combines an optional agent profile (--as / MILL_PROFILE) with a base human owner.
func FormatDelegatedOwner(profile, baseOwner string) string {
	p := strings.TrimSpace(profile)
	o := strings.TrimSpace(baseOwner)
	if p == "" {
		return o
	}
	if o == "" || o == p || strings.Contains(o, " via ") {
		return p
	}
	return p + " via " + o
}

// ComputeCycleTime computes average, median (p50), and max cycle time in seconds for merged slices.
func ComputeCycleTime(sliceList []Slice) CycleTimeStats {
	var durations []int
	var total int
	for _, s := range sliceList {
		if s.State != StateMerged || s.CreatedAt.IsZero() || s.UpdatedAt.IsZero() {
			continue
		}
		sec := int(s.UpdatedAt.Sub(s.CreatedAt).Seconds())
		if sec < 0 {
			sec = 0
		}
		durations = append(durations, sec)
		total += sec
	}
	n := len(durations)
	if n == 0 {
		return CycleTimeStats{}
	}
	slices.Sort(durations)
	p50 := float64(durations[n/2])
	if n%2 == 0 {
		p50 = float64(durations[n/2-1]+durations[n/2]) / 2
	}
	return CycleTimeStats{
		MergedCount: n,
		AvgSec:      float64(total) / float64(n),
		P50Sec:      p50,
		MaxSec:      durations[n-1],
	}
}

type telemetryAcc struct {
	key         string
	runs        int
	greenRuns   int
	totalDurSec int
	totalTokens int
	totalCost   float64
}

// BuildTelemetryBreakdown groups run events by keyFn and returns sorted breakdown metrics.
func BuildTelemetryBreakdown(events []RunEvent, keyFn func(RunEvent) string) []TelemetryBreakdown {
	accMap := make(map[string]*telemetryAcc)
	for _, ev := range events {
		k := strings.TrimSpace(keyFn(ev))
		if k == "" {
			continue
		}
		acc := accMap[k]
		if acc == nil {
			acc = &telemetryAcc{key: k}
			accMap[k] = acc
		}
		acc.runs++
		if ev.Verdict == VerdictGreen {
			acc.greenRuns++
		}
		acc.totalDurSec += ev.DurationSec
		acc.totalTokens += ev.TokensIn + ev.TokensOut
		acc.totalCost += ev.CostUSD
	}
	out := make([]TelemetryBreakdown, 0, len(accMap))
	for _, acc := range accMap {
		out = append(out, TelemetryBreakdown{
			Key:         acc.key,
			Runs:        acc.runs,
			GreenRuns:   acc.greenRuns,
			GreenRate:   float64(acc.greenRuns) / float64(acc.runs),
			AvgDurSec:   float64(acc.totalDurSec) / float64(acc.runs),
			TotalTokens: acc.totalTokens,
			TotalCost:   acc.totalCost,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Runs != out[j].Runs {
			return out[i].Runs > out[j].Runs
		}
		return out[i].Key < out[j].Key
	})
	return out
}
