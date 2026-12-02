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

export type ViewTab = "board" | "ledger" | "hotspots";

export type QuickFilter = "" | "ready_for_human" | "high_risk" | "expired";

export interface Slice {
  id: string;
  repo: string;
  title: string;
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

export interface StatsSummary {
  total_slices: number;
  by_state?: Record<string, number>;
  total_runs: number;
  green_runs: number;
  red_runs: number;
  total_amendments: number;
  total_findings: number;
  total_cost_usd: number;
  cycle_time?: CycleTimeStats;
  by_model?: TelemetryBreakdown[];
  by_harness?: TelemetryBreakdown[];
}

export interface HotspotSlice {
  slice_id: string;
  title?: string;
  total_runs: number;
  red_runs: number;
  amendments: number;
  footprint_findings: number;
}

export interface FailurePattern {
  key: string;
  count: number;
  slice_ids: string[];
}

export interface ObserverReport {
  total_events: number;
  red_events: number;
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
