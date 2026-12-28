package domain

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

const pulseWindowDays = 7

// HeatmapBucket aggregates run verdicts and friction signals for one UTC calendar day.
type HeatmapBucket struct {
	Date       string `json:"date"`
	Green      int    `json:"green"`
	Red        int    `json:"red"`
	Other      int    `json:"other"`
	Amendments int    `json:"amendments"`
	Findings   int    `json:"findings"`
	TopSliceID string `json:"top_slice_id,omitempty"`
}

// FactoryPulse summarizes 7-day pipeline health, Clean Pass Rate, and next-action triage.
type FactoryPulse struct {
	WindowDays        int             `json:"window_days"`
	CleanPassRate     *float64        `json:"clean_pass_rate,omitempty"`
	CleanGreenRuns7d  int             `json:"clean_green_runs_7d"`
	JudgedRuns7d      int             `json:"judged_runs_7d"`
	RedRuns7d         int             `json:"red_runs_7d"`
	Merged7d          int             `json:"merged_7d"`
	ActiveInFlight    int             `json:"active_in_flight"`
	ReadyForHuman     int             `json:"ready_for_human"`
	HighRiskOpen      int             `json:"high_risk_open"`
	Status            string          `json:"status"`
	Takeaway          string          `json:"takeaway"`
	NextActionSliceID string          `json:"next_action_slice_id,omitempty"`
	Heatmap7d         []HeatmapBucket `json:"heatmap_7d"`
}

// SliceDiagnosis provides a deterministic, read-only friction summary for a single slice.
type SliceDiagnosis struct {
	SliceID          string   `json:"slice_id"`
	Stalled          bool     `json:"stalled"`
	Summary          string   `json:"summary"`
	Signals          []string `json:"signals"`
	SuggestedAction  string   `json:"suggested_action"`
	RedRuns          int      `json:"red_runs"`
	TotalAmendments  int      `json:"total_amendments"`
	TotalFindings    int      `json:"total_findings"`
	LastFailurePhase string   `json:"last_failure_phase,omitempty"`
}

// ComputeFactoryPulse derives the 7-day Clean Pass Rate, daily heatmap, status, and next action.
func ComputeFactoryPulse(slices []Slice, runs []RunEvent, now time.Time) FactoryPulse {
	nowUTC := now.UTC()
	today := utcDayStart(nowUTC)
	windowStart := today.AddDate(0, 0, -(pulseWindowDays - 1))

	pulse := FactoryPulse{
		WindowDays: pulseWindowDays,
		Heatmap7d:  initHeatmapBuckets(windowStart),
	}

	freshnessSlices := make(map[string]bool)
	for _, sl := range slices {
		if sl.Kind == KindFreshness {
			freshnessSlices[sl.ID] = true
		}
	}

	hasStalled := tallySlicePulse(&pulse, slices, windowStart, nowUTC)
	tallyRunPulse(&pulse, runs, freshnessSlices, windowStart)

	if pulse.JudgedRuns7d > 0 {
		rate := math.Round(float64(pulse.CleanGreenRuns7d)*1000/float64(pulse.JudgedRuns7d)) / 10
		pulse.CleanPassRate = &rate
	}

	nextID, nextIsHighRisk := pickNextActionSlice(slices, nowUTC)
	pulse.NextActionSliceID = nextID
	pulse.Status = classifyPulseStatus(pulse, hasStalled)
	pulse.Takeaway = buildPulseTakeaway(pulse, hasStalled, nextIsHighRisk)
	return pulse
}

func utcDayStart(t time.Time) time.Time {
	u := t.UTC()
	return time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)
}

func initHeatmapBuckets(windowStart time.Time) []HeatmapBucket {
	buckets := make([]HeatmapBucket, pulseWindowDays)
	for i := range pulseWindowDays {
		buckets[i] = HeatmapBucket{Date: windowStart.AddDate(0, 0, i).Format("2006-01-02")}
	}
	return buckets
}

func isInFlightState(st SliceState) bool {
	return st == StateClaimed || st == StateRed || st == StateGreen || st == StateInReview
}

func isLeaseExpiredAt(sl Slice, now time.Time) bool {
	if sl.State == StateMerged || sl.State == StateReadyForHuman || sl.Owner == "" || sl.LeaseExpiresAt == nil {
		return false
	}
	return !sl.LeaseExpiresAt.After(now)
}

func tallySlicePulse(pulse *FactoryPulse, slices []Slice, windowStart, now time.Time) bool {
	hasStalled := false
	for _, sl := range slices {
		if sl.State == StateMerged {
			if !sl.UpdatedAt.Before(windowStart) && !sl.UpdatedAt.After(now) {
				pulse.Merged7d++
			}
			continue
		}
		if sl.Risk == RiskHigh {
			pulse.HighRiskOpen++
		}
		if sl.State == StateReadyForHuman {
			pulse.ReadyForHuman++
		} else if isInFlightState(sl.State) {
			pulse.ActiveInFlight++
		}
		if sl.State == StateRed || sl.BlockReason != "" || isLeaseExpiredAt(sl, now) {
			hasStalled = true
		}
	}
	return hasStalled
}

func tallyRunPulse(pulse *FactoryPulse, runs []RunEvent, freshnessSlices map[string]bool, windowStart time.Time) {
	dayScores := make([]map[string]int, pulseWindowDays)
	for i := range pulseWindowDays {
		dayScores[i] = make(map[string]int)
	}
	for _, ev := range runs {
		if freshnessSlices[ev.SliceID] || strings.EqualFold(strings.TrimSpace(ev.Phase), string(KindFreshness)) {
			continue
		}
		day := utcDayStart(ev.CreatedAt)
		idx := int(day.Sub(windowStart) / (24 * time.Hour))
		if idx < 0 || idx >= pulseWindowDays {
			continue
		}
		b := &pulse.Heatmap7d[idx]
		b.Amendments += ev.Amendments
		b.Findings += ev.FootprintFindings
		score := ev.Amendments*3 + ev.FootprintFindings*3 + 1
		switch ev.Verdict {
		case VerdictGreen:
			b.Green++
			pulse.JudgedRuns7d++
			if ev.Amendments == 0 && ev.FootprintFindings == 0 {
				pulse.CleanGreenRuns7d++
			}
		case VerdictRed:
			b.Red++
			pulse.JudgedRuns7d++
			pulse.RedRuns7d++
			score += 10
		case VerdictUndecidable:
			b.Other++
			pulse.JudgedRuns7d++
			score += 5
		default:
			b.Other++
		}
		if ev.SliceID != "" {
			dayScores[idx][ev.SliceID] += score
		}
	}
	for i := range pulseWindowDays {
		pulse.Heatmap7d[i].TopSliceID = pickTopSlice(dayScores[i])
	}
}

func pickTopSlice(scores map[string]int) string {
	bestID := ""
	bestScore := -1
	for id, sc := range scores {
		if sc > bestScore || (sc == bestScore && (bestID == "" || id < bestID)) {
			bestID = id
			bestScore = sc
		}
	}
	return bestID
}

func riskPriority(r RiskLevel) int {
	switch r {
	case RiskHigh:
		return 3
	case RiskMedium:
		return 2
	default:
		return 1
	}
}

func sliceActionPriority(sl Slice, now time.Time) int {
	if sl.State == StateReadyForHuman {
		return 300 + riskPriority(sl.Risk)*10
	}
	if sl.State == StateRed || sl.BlockReason != "" || isLeaseExpiredAt(sl, now) {
		return 200 + riskPriority(sl.Risk)*10
	}
	if isInFlightState(sl.State) {
		return 100 + riskPriority(sl.Risk)*10
	}
	return 0
}

func pickNextActionSlice(slices []Slice, now time.Time) (string, bool) {
	var candidates []Slice
	for _, sl := range slices {
		if sliceActionPriority(sl, now) > 0 {
			candidates = append(candidates, sl)
		}
	}
	if len(candidates) == 0 {
		return "", false
	}
	sort.Slice(candidates, func(i, j int) bool {
		pi := sliceActionPriority(candidates[i], now)
		pj := sliceActionPriority(candidates[j], now)
		if pi != pj {
			return pi > pj
		}
		if !candidates[i].CreatedAt.Equal(candidates[j].CreatedAt) {
			return candidates[i].CreatedAt.Before(candidates[j].CreatedAt)
		}
		return candidates[i].ID < candidates[j].ID
	})
	return candidates[0].ID, candidates[0].Risk == RiskHigh
}

func classifyPulseStatus(p FactoryPulse, hasStalled bool) string {
	if hasStalled {
		return "stalled"
	}
	if p.HighRiskOpen > 0 || (p.CleanPassRate != nil && *p.CleanPassRate < 80) {
		return "degraded"
	}
	if p.JudgedRuns7d > 0 || p.Merged7d > 0 || p.ActiveInFlight > 0 || p.ReadyForHuman > 0 {
		return "healthy"
	}
	return "idle"
}

func buildPulseTakeaway(p FactoryPulse, hasStalled, nextIsHighRisk bool) string {
	if p.ReadyForHuman > 0 {
		noun := "slices"
		if p.ReadyForHuman == 1 {
			noun = "slice"
		}
		if nextIsHighRisk && p.NextActionSliceID != "" {
			return fmt.Sprintf("%d %s ready for sign-off — review high-risk %s first", p.ReadyForHuman, noun, p.NextActionSliceID)
		}
		return fmt.Sprintf("%d %s ready for human sign-off (%s next)", p.ReadyForHuman, noun, p.NextActionSliceID)
	}
	if hasStalled && p.NextActionSliceID != "" {
		return fmt.Sprintf("Pipeline friction on %s — inspect stall signals before resuming", p.NextActionSliceID)
	}
	if p.ActiveInFlight > 0 {
		return fmt.Sprintf("%d active in flight · 0 waiting for human sign-off", p.ActiveInFlight)
	}
	if p.Merged7d > 0 {
		noun := "slices"
		if p.Merged7d == 1 {
			noun = "slice"
		}
		return fmt.Sprintf("Inbox zero — %d %s merged this week", p.Merged7d, noun)
	}
	return "No recent runs recorded in the last 7 days"
}

// DiagnoseSlice produces a deterministic, read-only stall diagnosis from a slice and its run ledger.
func DiagnoseSlice(sl Slice, runs []RunEvent, now time.Time) SliceDiagnosis {
	leaseExpired := isLeaseExpiredAt(sl, now.UTC())
	diag := SliceDiagnosis{SliceID: sl.ID}
	aggregateRunFriction(runs, &diag)
	diag.Signals = collectDiagnosisSignals(sl, diag, leaseExpired)
	diag.Stalled = isSliceStalled(sl, diag, leaseExpired)
	diag.Summary, diag.SuggestedAction = buildDiagnosisSummary(sl, diag, leaseExpired)
	return diag
}

func aggregateRunFriction(runs []RunEvent, diag *SliceDiagnosis) {
	var (
		lastFailureTime time.Time
		lastFailureID   int64
	)
	for _, ev := range runs {
		diag.TotalAmendments += ev.Amendments
		diag.TotalFindings += ev.FootprintFindings
		if ev.Verdict == VerdictRed {
			diag.RedRuns++
			if ev.Phase != "" && isNewerFailure(ev, diag.LastFailurePhase, lastFailureTime, lastFailureID) {
				diag.LastFailurePhase = ev.Phase
				lastFailureTime = ev.CreatedAt
				lastFailureID = ev.ID
			}
		}
	}
}

func collectDiagnosisSignals(sl Slice, diag SliceDiagnosis, leaseExpired bool) []string {
	signals := []string{}
	if sl.BlockReason != "" {
		signals = append(signals, "Blocked: "+strings.TrimSpace(sl.BlockReason))
	}
	if sl.State == StateRed || sl.LastVerdict == VerdictRed {
		signals = append(signals, "Latest gate verdict is RED")
	}
	if leaseExpired {
		signals = append(signals, fmt.Sprintf("Active lease for %s expired", sl.Owner))
	}
	if diag.RedRuns > 0 {
		signals = append(signals, fmt.Sprintf("%d RED run(s) recorded (last failure phase: %s)", diag.RedRuns, nonEmpty(diag.LastFailurePhase, "verify")))
	}
	if diag.TotalAmendments > 0 {
		signals = append(signals, fmt.Sprintf("%d intent amendment(s) across runs", diag.TotalAmendments))
	}
	if diag.TotalFindings > 0 {
		signals = append(signals, fmt.Sprintf("%d footprint finding(s) recorded", diag.TotalFindings))
	}
	if sl.Attempt > 1 {
		signals = append(signals, fmt.Sprintf("Attempt %d (multiple lease handoffs)", sl.Attempt))
	}
	return signals
}

func isSliceStalled(sl Slice, diag SliceDiagnosis, leaseExpired bool) bool {
	if sl.State == StateMerged || len(diag.Signals) == 0 {
		return false
	}
	return sl.BlockReason != "" ||
		sl.State == StateRed ||
		sl.LastVerdict == VerdictRed ||
		leaseExpired ||
		diag.RedRuns > 0 ||
		diag.TotalAmendments > 0 ||
		diag.TotalFindings > 0
}

func isNewerFailure(ev RunEvent, currentPhase string, lastTime time.Time, lastID int64) bool {
	if currentPhase == "" {
		return true
	}
	if ev.CreatedAt.After(lastTime) {
		return true
	}
	return ev.CreatedAt.Equal(lastTime) && ev.ID > lastID
}

func nonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}

func buildDiagnosisSummary(sl Slice, diag SliceDiagnosis, leaseExpired bool) (string, string) {
	if !diag.Stalled {
		return "No stall or friction signals detected in the run ledger.", "Verify branch in Git and run ./scripts/check.sh before merging."
	}
	if sl.BlockReason != "" {
		return "Slice is explicitly blocked awaiting human input.", "Resolve the blocker, then re-claim or resume the slice via CLI."
	}
	if leaseExpired {
		return "Lease expired before completion; the last harness stopped heartbeating.", fmt.Sprintf("Take over with `mill slice claim --id %s --owner \"$USER\" --ttl 30m` and run `./scripts/check.sh`.", sl.ID)
	}
	if diag.RedRuns > 0 || sl.State == StateRed {
		return fmt.Sprintf("Gate failed (%d RED run(s), %d amendment(s), %d finding(s)).", diag.RedRuns, diag.TotalAmendments, diag.TotalFindings), "Inspect the latest RED run notes below and reproduce with `./scripts/check.sh`."
	}
	return fmt.Sprintf("Elevated friction detected (%d amendment(s), %d footprint finding(s)).", diag.TotalAmendments, diag.TotalFindings), "Audit diff against declared footprint and run `./scripts/check.sh` before ratification."
}
