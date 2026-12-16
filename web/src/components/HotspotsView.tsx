import { useEffect, useRef, useState } from "react";
import type { ObserverReport, Slice, StatsSummary } from "@/types/mill";
import { formatCost, formatDuration, formatTokens } from "@/lib/format";
import { Button } from "@/components/ui/button";
import { NumberTicker } from "@/components/ui/number-ticker";
import { cn } from "@/lib/utils";

interface HotspotsViewProps {
  stats: StatsSummary | null;
  report: ObserverReport | null;
  slices: Slice[];
  onOpenSlice: (sl: Slice) => void;
  onAnnounce: (msg: string) => void;
}

export function HotspotsView({
  stats,
  report,
  slices,
  onOpenSlice,
  onAnnounce,
}: HotspotsViewProps) {
  const [copyLabel, setCopyLabel] = useState("Copy report JSON");
  const copyTimerRef = useRef<number | null>(null);
  const sliceMap = new Map(slices.map((s) => [s.id, s]));

  useEffect(() => {
    return () => {
      if (copyTimerRef.current !== null) window.clearTimeout(copyTimerRef.current);
    };
  }, []);

  const s = stats ?? {
    total_slices: 0,
    total_runs: 0,
    green_runs: 0,
    red_runs: 0,
    total_amendments: 0,
    total_findings: 0,
    total_cost_usd: 0,
    cycle_time: { merged_count: 0, avg_sec: 0, p50_sec: 0, max_sec: 0 },
  };
  const judged = s.green_runs + s.red_runs;
  const passRate = judged > 0 ? Math.round((s.green_runs / judged) * 100) : null;

  const telemetrySrc =
    report && ((report.by_model?.length ?? 0) > 0 || (report.by_harness?.length ?? 0) > 0)
      ? report
      : stats;

  const telemetryRows = [
    ...(telemetrySrc?.by_model ?? []).map((item) => ({ scope: "model", item })),
    ...(telemetrySrc?.by_harness ?? []).map((item) => ({ scope: "harness", item })),
  ];

  const handleCopyReport = async () => {
    if (!report) return;
    try {
      await navigator.clipboard.writeText(JSON.stringify(report, null, 2));
      setCopyLabel("Copied JSON");
      onAnnounce("Copied observer report JSON");
    } catch {
      setCopyLabel("Copy failed");
      onAnnounce("Failed to copy observer report JSON");
    }
    if (copyTimerRef.current !== null) window.clearTimeout(copyTimerRef.current);
    copyTimerRef.current = window.setTimeout(() => setCopyLabel("Copy report JSON"), 1400);
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <div className="flex flex-wrap items-center gap-2">
            <h1 className="m-0 text-[18px] font-semibold tracking-[-0.02em] text-[var(--ink)]">Observer hotspots</h1>
            <span className="inline-flex items-center rounded-[4px] border border-[var(--border)] bg-[var(--surface-subtle)] px-2 py-0.5 text-[12px] font-medium text-[var(--muted)]">
              Global · all repos
            </span>
          </div>
          <p className="mt-0.5 text-[13px] text-[var(--muted)]">
            {report && report.total_events > 0
              ? `${report.total_events >= 100 ? "Latest 100 events analyzed" : `${report.total_events} events`} · ${report.red_events} red · ${report.slice_ids.length} slices · KPIs below are all-time`
              : "No run ledger events recorded yet."}
          </p>
        </div>
        <Button variant="ghost" size="sm" disabled={!report} onClick={handleCopyReport}>
          {copyLabel}
        </Button>
      </div>

      {/* Editorial hairline-divided KPI stat band (no 6 separate rounded boxes) */}
      <section
        aria-label="Global telemetry summary"
        className="grid grid-cols-2 divide-x divide-y divide-[var(--border)] border-y border-[var(--border)] sm:grid-cols-3 lg:grid-cols-6 lg:divide-y-0"
      >
        <KpiCard label="Total slices">
          <NumberTicker value={s.total_slices} />
        </KpiCard>
        <KpiCard label="Check pass rate">
          {passRate !== null ? <NumberTicker value={passRate} format={(n) => `${Math.round(n)}%`} /> : "—"}
        </KpiCard>
        <KpiCard label="Amendments" title="Mid-slice plan or intent-lock scope changes">
          <NumberTicker value={s.total_amendments} />
        </KpiCard>
        <KpiCard label="Footprint findings" title="Files modified outside the locked IntentGate footprint">
          <NumberTicker value={s.total_findings} />
        </KpiCard>
        <KpiCard label="Avg cycle time">
          {s.cycle_time && s.cycle_time.merged_count > 0 ? formatDuration(s.cycle_time.avg_sec) : "—"}
        </KpiCard>
        <KpiCard label="Total spend">
          {formatCost(s.total_cost_usd)}
        </KpiCard>
      </section>

      <div className="space-y-6">
        <div>
          <h2 className="mb-2 text-[15px] font-semibold text-[var(--ink)]">Recurring failure patterns</h2>
          <div className="overflow-x-auto border-y border-[var(--border)] bg-[var(--bg)]">
            <table className="w-full border-collapse text-left">
              <thead>
                <tr className="border-b border-[var(--border)] text-[12px] font-medium text-[var(--muted)]">
                  <th className="px-3 py-2.5">Pattern</th>
                  <th className="px-3 py-2.5 text-right">Count</th>
                  <th className="px-3 py-2.5">Slices</th>
                </tr>
              </thead>
              <tbody>
                {!report?.patterns?.length ? (
                  <tr>
                    <td colSpan={3} className="px-3 py-3 text-[13px] text-[var(--muted)]">
                      No recurring failure patterns
                    </td>
                  </tr>
                ) : (
                  report.patterns.map((p) => (
                    <tr key={p.key} className="border-b border-[var(--border)] last:border-b-0 hover:bg-[var(--surface-subtle)]">
                      <td className="px-3 py-2.5 font-mono text-[13px]">{p.key}</td>
                      <td className="px-3 py-2.5 text-right font-mono text-[13px]">{p.count}</td>
                      <td className="px-3 py-2.5">
                        <div className="flex flex-wrap gap-1.5 font-mono text-[12px]">
                          {(p.slice_ids ?? []).map((sid) => {
                            const sl = sliceMap.get(sid);
                            return sl ? (
                              <button
                                key={sid}
                                type="button"
                                onClick={() => onOpenSlice(sl)}
                                className="-mx-1 -my-0.5 inline-flex min-h-6 cursor-pointer items-center rounded-[4px] bg-transparent px-1 py-0.5 font-mono text-[var(--accent)] underline underline-offset-2 hover:bg-[var(--surface-subtle)]"
                              >
                                {sid}
                              </button>
                            ) : (
                              <span key={sid}>{sid}</span>
                            );
                          })}
                        </div>
                      </td>
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </div>
        </div>

        <div>
          <h2 className="mb-2 text-[15px] font-semibold text-[var(--ink)]">Model &amp; harness telemetry</h2>
          <div className="overflow-x-auto border-y border-[var(--border)] bg-[var(--bg)]">
            <table className="w-full border-collapse text-left">
              <thead>
                <tr className="border-b border-[var(--border)] text-[12px] font-medium text-[var(--muted)]">
                  <th className="px-3 py-2.5">Scope</th>
                  <th className="px-3 py-2.5">Key</th>
                  <th className="px-3 py-2.5 text-right">Runs</th>
                  <th className="px-3 py-2.5 text-right">Green rate</th>
                  <th className="px-3 py-2.5 text-right">Avg dur</th>
                  <th className="px-3 py-2.5 text-right">Tokens</th>
                  <th className="px-3 py-2.5 text-right">Spend</th>
                </tr>
              </thead>
              <tbody>
                {telemetryRows.length === 0 ? (
                  <tr>
                    <td colSpan={7} className="px-3 py-3 text-[13px] text-[var(--muted)]">
                      No model/harness telemetry recorded yet
                    </td>
                  </tr>
                ) : (
                  telemetryRows.map(({ scope, item }) => {
                    const pct = Math.round((item.green_rate || 0) * 100);
                    return (
                      <tr key={`${scope}-${item.key}`} className="border-b border-[var(--border)] last:border-b-0 hover:bg-[var(--surface-subtle)]">
                        <td className="px-3 py-2.5 font-mono text-[12px] text-[var(--muted)]">{scope}</td>
                        <td className="px-3 py-2.5 font-mono text-[13px]">{item.key}</td>
                        <td className="px-3 py-2.5 text-right font-mono text-[13px]">{item.runs}</td>
                        <td className={cn("px-3 py-2.5 text-right font-mono text-[13px]", pct < 70 ? "font-semibold text-[var(--red)]" : "")}>
                          {pct}%
                        </td>
                        <td className={cn("px-3 py-2.5 text-right font-mono text-[13px]", item.avg_duration_s <= 0 && "text-[var(--muted)]")}>
                          {formatDuration(item.avg_duration_s)}
                        </td>
                        <td className={cn("px-3 py-2.5 text-right font-mono text-[13px]", (item.total_tokens || 0) <= 0 && "text-[var(--muted)]")}>
                          {formatTokens(item.total_tokens)}
                        </td>
                        <td className={cn("px-3 py-2.5 text-right font-mono text-[13px]", (item.total_cost_usd || 0) <= 0 && "text-[var(--muted)]")}>
                          {formatCost(item.total_cost_usd)}
                        </td>
                      </tr>
                    );
                  })
                )}
              </tbody>
            </table>
          </div>
        </div>

        <div>
          <h2 className="mb-2 text-[15px] font-semibold text-[var(--ink)]">Hotspot slices</h2>
          <div className="overflow-x-auto border-y border-[var(--border)] bg-[var(--bg)]">
            <table className="w-full border-collapse text-left">
              <thead>
                <tr className="border-b border-[var(--border)] text-[12px] font-medium text-[var(--muted)]">
                  <th className="px-3 py-2.5">Slice</th>
                  <th className="px-3 py-2.5">Title</th>
                  <th className="px-3 py-2.5 text-right">Runs</th>
                  <th className="px-3 py-2.5 text-right">Red</th>
                  <th className="px-3 py-2.5 text-right">Amendments</th>
                  <th className="px-3 py-2.5 text-right">Findings</th>
                </tr>
              </thead>
              <tbody>
                {!report?.hotspots?.length ? (
                  <tr>
                    <td colSpan={6} className="px-3 py-3 text-[13px] text-[var(--muted)]">
                      No hotspot slices
                    </td>
                  </tr>
                ) : (
                  report.hotspots.map((h) => {
                    const sl = sliceMap.get(h.slice_id);
                    return (
                      <tr key={h.slice_id} className="border-b border-[var(--border)] last:border-b-0 hover:bg-[var(--surface-subtle)]">
                        <td className="px-3 py-2.5 font-mono text-[13px] whitespace-nowrap">
                          {sl ? (
                            <button
                              type="button"
                              onClick={() => onOpenSlice(sl)}
                              className="-mx-1.5 -my-0.5 inline-flex min-h-6 cursor-pointer items-center rounded-[4px] bg-transparent px-1.5 py-0.5 font-mono text-[var(--accent)] underline underline-offset-2 hover:bg-[var(--surface-subtle)]"
                            >
                              {h.slice_id}
                            </button>
                          ) : (
                            h.slice_id
                          )}
                        </td>
                        <td className="max-w-[320px] break-words px-3 py-2.5 text-[13px]">{h.title || "—"}</td>
                        <td className="px-3 py-2.5 text-right font-mono text-[13px]">{h.total_runs}</td>
                        <td className={cn("px-3 py-2.5 text-right font-mono text-[13px]", h.red_runs > 0 ? "font-semibold text-[var(--red)]" : "text-[var(--muted)]")}>
                          {h.red_runs}
                        </td>
                        <td className={cn("px-3 py-2.5 text-right font-mono text-[13px]", h.amendments > 0 ? "font-semibold text-[var(--amber)]" : "text-[var(--muted)]")}>
                          {h.amendments}
                        </td>
                        <td className={cn("px-3 py-2.5 text-right font-mono text-[13px]", h.footprint_findings > 0 ? "font-semibold text-[var(--red)]" : "text-[var(--muted)]")}>
                          {h.footprint_findings}
                        </td>
                      </tr>
                    );
                  })
                )}
              </tbody>
            </table>
          </div>
        </div>
      </div>
    </div>
  );
}

function KpiCard({ label, title, children }: { label: string; title?: string; children: React.ReactNode }) {
  return (
    <div title={title} className="grid gap-1 px-4 py-3.5 lg:first:pl-0">
      <span className="text-[12px] text-[var(--muted)]">{label}</span>
      <strong className="text-[26px] font-medium tracking-[-0.03em] text-[var(--ink)]">{children}</strong>
    </div>
  );
}
