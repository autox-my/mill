export type SliceState =
  | "spec"
  | "locked"
  | "claimed"
  | "red"
  | "green"
  | "in_review"
  | "ready_for_human"
  | "merged";

export type Verdict = "pending" | "GREEN" | "RED" | "UNDECIDABLE";

export type RiskLevel = "low" | "medium" | "high";

export type SliceKind = "feature" | "freshness" | "maintenance";

export type ViewTab = "board" | "ledger" | "hotspots";

export type QuickFilter = "" | "ready_for_human" | "high_risk" | "expired";

export interface Slice {
  id: string;
  repo: string;
  title: string;
  kind?: SliceKind;
  claims?: string[];
  needs?: string[];
  intent_lock?: string;
  branch?: string;
  state: SliceState;
  owner?: string;
  lease_expires_at?: string;
  attempt: number;
  last_verdict: Verdict;
  risk: RiskLevel;
  block_reason?: string;
  created_at?: string;
  updated_at?: string;
}

export interface RunEvent {
  id: number;
  slice_id: string;
  harness: string;
  actor?: string;
  model?: string;
  phase: string;
  verdict: Verdict;
  duration_sec: number;
  tokens_in?: number;
  tokens_out?: number;
  cost_usd?: number;
  amendments: number;
  footprint_findings: number;
  req_diff_direction?: string;
  notes?: string;
  evidence?: string[];
  created_at?: string;
}

export interface SessionInfo {
  authenticated: boolean;
  auth_method?: string;
  user?: string;
}

export interface TelemetryBreakdown {
  key: string;
  runs: number;
  green_runs: number;
  green_rate: number;
  avg_duration_s: number;
  total_tokens: number;
  total_cost_usd: number;
}

export interface CycleTimeStats {
  merged_count: number;
  avg_sec: number;
  p50_sec: number;
  max_sec: number;
}

export interface HeatmapBucket {
  date: string;
  green: number;
  red: number;
  other: number;
  amendments: number;
  findings: number;
  top_slice_id?: string;
}

export interface FactoryPulse {
  window_days: number;
  clean_pass_rate?: number;
  clean_green_runs_7d: number;
  judged_runs_7d: number;
  red_runs_7d: number;
  merged_7d: number;
  active_in_flight: number;
  ready_for_human: number;
  high_risk_open: number;
  status: "healthy" | "degraded" | "stalled" | "idle";
  takeaway: string;
  next_action_slice_id?: string;
  heatmap_7d: HeatmapBucket[];
}

export interface SliceDiagnosis {
  slice_id: string;
  stalled: boolean;
  summary: string;
  signals: string[];
  suggested_action: string;
  red_runs: number;
  total_amendments: number;
  total_findings: number;
  last_failure_phase?: string;
}

export interface StatsSummary {
  total_slices: number;
  by_state?: Record<string, number>;
  total_runs: number;
  green_runs: number;
  red_runs: number;
  total_amendments: number;
  total_findings: number;
  total_tokens_in?: number;
  total_tokens_out?: number;
  total_cost_usd: number;
  avg_cost_per_merged_usd?: number;
  avg_tokens_per_merged?: number;
  cycle_time?: CycleTimeStats;
  by_model?: TelemetryBreakdown[];
  by_harness?: TelemetryBreakdown[];
  pulse?: FactoryPulse;
}

export interface HotspotSlice {
  slice_id: string;
  title?: string;
  state?: SliceState;
  total_runs: number;
  red_runs: number;
  amendments: number;
  footprint_findings: number;
  phases?: string[];
  sample_notes?: string[];
}

export interface FailurePattern {
  key: string;
  count: number;
  slice_ids: string[];
}

export interface ObserverReport {
  total_events: number;
  red_events: number;
  total_amendments?: number;
  total_footprint_findings?: number;
  total_tokens?: number;
  total_cost_usd?: number;
  cycle_time?: CycleTimeStats;
  slice_ids: string[];
  hotspots: HotspotSlice[];
  patterns?: FailurePattern[];
  by_model?: TelemetryBreakdown[];
  by_harness?: TelemetryBreakdown[];
}

export interface BootstrapPayload {
  stats?: StatsSummary | null;
  slices?: Slice[];
  runs?: RunEvent[];
  report?: ObserverReport | null;
}

declare global {
  interface Window {
    __MILL_BOOTSTRAP__?: BootstrapPayload;
  }
}
