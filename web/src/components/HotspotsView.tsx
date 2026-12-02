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
            <h2 className="m-0 text-[18px] font-semibold text-[var(--ink)]">Observer hotspots</h2>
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

      {/* Cumulative KPI strip */}
      <section aria-label="Global telemetry summary" className="grid grid-cols-[repeat(auto-fit,minmax(160px,1fr))] gap-3">
        <KpiCard label="Total slices">
          <NumberTicker value={s.total_slices} />
        </KpiCard>
        <KpiCard label="Check pass rate">
          {passRate !== null ? <NumberTicker value={passRate} format={(n) => `${Math.round(n)}%`} /> : "—"}
        </KpiCard>
        <KpiCard label="Amendments">
          <NumberTicker value={s.total_amendments} />
        </KpiCard>
        <KpiCard label="Footprint findings">
          <NumberTicker value={s.total_findings} />
        </KpiCard>
        <KpiCard label="Avg cycle time">
          {s.cycle_time && s.cycle_time.merged_count > 0 ? formatDuration(s.cycle_time.avg_sec) : "—"}
        </KpiCard>
        <KpiCard label="Total spend">
          {formatCost(s.total_cost_usd)}
        </KpiCard>
      </section>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-[2fr_1fr]">
        <div>
          <h3 className="mb-2 text-[15px] font-semibold text-[var(--ink)]">Hotspot slices</h3>
          <div className="overflow-x-auto rounded-[var(--radius)] border border-[var(--border)] bg-[var(--surface)]">
            <table className="w-full border-collapse text-left">
              <thead>
                <tr className="border-b border-[var(--border)] bg-[var(--surface-subtle)] text-[13px] font-semibold text-[var(--muted)]">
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
                                className="-mx-1.5 -my-0.5 cursor-pointer rounded-[4px] bg-transparent px-1.5 py-0.5 font-mono text-[var(--accent)] underline underline-offset-2 hover:bg-[var(--surface-subtle)]"
                              >
                                {h.slice_id}
                              </button>
                          ) : (
                            h.slice_id
                          )}
                        </td>
                        <td className="px-3 py-2.5 text-[13px]">{h.title || "—"}</td>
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

        <div>
          <h3 className="mb-2 text-[15px] font-semibold text-[var(--ink)]">Recurring failure patterns</h3>
          <div className="overflow-x-auto rounded-[var(--radius)] border border-[var(--border)] bg-[var(--surface)]">
            <table className="w-full border-collapse text-left">
              <thead>
                <tr className="border-b border-[var(--border)] bg-[var(--surface-subtle)] text-[13px] font-semibold text-[var(--muted)]">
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
                                className="-mx-1 -my-0.5 cursor-pointer rounded-[4px] bg-transparent px-1 py-0.5 font-mono text-[var(--accent)] underline underline-offset-2 hover:bg-[var(--surface-subtle)]"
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
      </div>

      <div>
        <h3 className="mb-2 text-[15px] font-semibold text-[var(--ink)]">Model &amp; harness telemetry</h3>
        <div className="overflow-x-auto rounded-[var(--radius)] border border-[var(--border)] bg-[var(--surface)]">
          <table className="w-full border-collapse text-left">
            <thead>
              <tr className="border-b border-[var(--border)] bg-[var(--surface-subtle)] text-[13px] font-semibold text-[var(--muted)]">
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
                      <td className="px-3 py-2.5 text-right font-mono text-[13px]">
                        {formatDuration(item.avg_duration_s)}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono text-[13px]">
                        {formatTokens(item.total_tokens)}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono text-[13px]">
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
    </div>
  );
}

function KpiCard({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="grid gap-1 rounded-[var(--radius)] border border-[var(--border)] bg-[var(--surface)] px-4 py-3.5">
      <span className="text-[13px] text-[var(--muted)]">{label}</span>
      <strong className="text-[24px] font-semibold tracking-[-0.02em] text-[var(--ink)]">{children}</strong>
    </div>
  );
}
