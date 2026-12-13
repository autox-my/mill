import type { ObserverReport, RunEvent, Slice, SliceDiagnosis, StatsSummary } from "@/types/mill";

export class ApiError extends Error {
  status: number;
  constructor(message: string, status: number) {
    super(message);
    this.status = status;
  }
}

export async function apiFetch<T>(
  path: string,
  opts: RequestInit & { skipAuthRedirect?: boolean } = {}
): Promise<T> {
  const { skipAuthRedirect, ...fetchOpts } = opts;
  const res = await fetch(path, {
    credentials: "same-origin",
    headers: { "Content-Type": "application/json", ...(fetchOpts.headers ?? {}) },
    ...fetchOpts,
  });
  if (res.status === 401) {
    const msg = skipAuthRedirect
      ? "Invalid API token. Verify MILL_API_TOKEN and try again."
      : "unauthorized";
    throw new ApiError(msg, 401);
  }
  if (!res.ok) {
    let msg = `HTTP ${res.status}`;
    try {
      const body = (await res.json()) as { error?: string };
      if (body?.error) msg = body.error;
    } catch {
      // keep HTTP status fallback
    }
    throw new ApiError(msg, res.status);
  }
  return (await res.json()) as T;
}

export interface SyncResult {
  stats?: StatsSummary;
  slices?: Slice[];
  runs?: RunEvent[];
  report?: ObserverReport;
  unauthorized: boolean;
  failedLabels: string[];
  anyFulfilled: boolean;
}

export async function fetchAllDashboardData(): Promise<SyncResult> {
  const labels = ["KPIs", "slices", "runs", "hotspots"] as const;
  const results = await Promise.allSettled([
    apiFetch<StatsSummary>("/stats"),
    apiFetch<Slice[]>("/slices"),
    apiFetch<RunEvent[]>("/runs?limit=100"),
    apiFetch<ObserverReport>("/observer/report?limit=100"),
  ]);

  const out: SyncResult = {
    unauthorized: false,
    failedLabels: [],
    anyFulfilled: false,
  };

  results.forEach((r, idx) => {
    if (r.status === "fulfilled") {
      out.anyFulfilled = true;
      if (idx === 0) out.stats = r.value as StatsSummary;
      if (idx === 1) out.slices = (r.value as Slice[]) ?? [];
      if (idx === 2) out.runs = (r.value as RunEvent[]) ?? [];
      if (idx === 3) out.report = r.value as ObserverReport;
    } else if (r.reason instanceof ApiError && r.reason.status === 401) {
      out.unauthorized = true;
    } else {
      out.failedLabels.push(labels[idx]);
    }
  });

  return out;
}

export function fetchSliceDiagnosis(sliceId: string): Promise<SliceDiagnosis> {
  return apiFetch<SliceDiagnosis>(`/slices/${encodeURIComponent(sliceId)}/diagnosis`);
}
