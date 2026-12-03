import type { ReactNode } from "react";
import type { RunEvent, Slice } from "@/types/mill";
import { formatDuration, formatRunTime, isLeaseExpired, plural } from "@/lib/format";
import { VerdictBadge } from "@/components/ui/badge";
import { cn } from "@/lib/utils";

interface LedgerViewProps {
  runs: RunEvent[];
  slices: Slice[];
  repoFilter: string;
  searchQuery: string;
  exceptionsOnly: boolean;
  onExceptionsOnlyChange: (next: boolean) => void;
  isSnapshot: boolean;
  filterControls?: ReactNode;
  onOpenSlice: (sl: Slice) => void;
}

function hasRunException(r: RunEvent): boolean {
  const dir = (r.req_diff_direction || "").toLowerCase();
  return (
    r.verdict === "RED" ||
    r.verdict === "UNDECIDABLE" ||
    r.amendments > 0 ||
    r.footprint_findings > 0 ||
    dir === "breaking" ||
    dir === "loosening"
  );
}

export function LedgerView({
  runs,
  slices,
  repoFilter,
  searchQuery,
  exceptionsOnly,
  onExceptionsOnlyChange,
  isSnapshot,
  filterControls,
  onOpenSlice,
}: LedgerViewProps) {
  const sliceMap = new Map(slices.map((s) => [s.id, s]));
  const q = searchQuery.trim().toLowerCase();

  const filtered = runs.filter((r) => {
    const sl = sliceMap.get(r.slice_id);
    if (repoFilter && (!sl || sl.repo !== repoFilter)) return false;
    if (exceptionsOnly && !hasRunException(r)) return false;
    if (q) {
      const hay = [
        `#${r.id}`,
        String(r.id),
        r.slice_id,
        sl?.repo,
        sl?.title,
        sl && isLeaseExpired(sl, isSnapshot) ? "expired" : "",
        r.harness,
        r.model,
        r.phase,
        r.verdict,
        r.req_diff_direction,
        r.notes,
      ]
        .filter(Boolean)
        .join(" ")
        .toLowerCase();
      if (!hay.includes(q)) return false;
    }
    return true;
  });

  return (
    <div className="space-y-4">
      <div
        id="filter-bar"
        role="search"
        aria-label="Filter runs"
        className="flex flex-wrap items-center justify-between gap-2.5 border-b border-[var(--border)] pb-3"
      >
        <div className="flex flex-wrap items-center gap-2.5">
          <h1 className="m-0 text-[18px] font-semibold tracking-[-0.02em] text-[var(--ink)]">Run ledger</h1>
          <button
            type="button"
            aria-pressed={exceptionsOnly}
            onClick={() => onExceptionsOnlyChange(!exceptionsOnly)}
            className={cn(
              "inline-flex cursor-pointer items-center rounded-[4px] border px-2 py-1 text-[12px] transition-colors active:scale-[0.98]",
              exceptionsOnly
                ? "border-[var(--red)] bg-[var(--red-bg)] font-medium text-[var(--red)]"
                : "border-[var(--border)] text-[var(--muted)] hover:border-[var(--border-strong)] hover:bg-[var(--surface)]"
            )}
          >
            Exceptions only
          </button>
          <span className="font-mono text-[12px] text-[var(--muted)]">
            {runs.length >= 100
              ? `Showing ${filtered.length} of latest 100 runs`
              : `${filtered.length} of ${runs.length} runs`}
          </span>
        </div>
        {filterControls && (
          <div className="flex min-w-0 flex-1 flex-wrap items-center justify-end gap-2 sm:flex-initial">
            {filterControls}
          </div>
        )}
      </div>

      <div className="overflow-x-auto border-y border-[var(--border)] bg-[var(--bg)]">
        <table className="w-full border-collapse text-left">
          <thead>
            <tr className="border-b border-[var(--border)] text-[12px] font-medium text-[var(--muted)]">
              <th className="px-3 py-2.5">Time / ID</th>
              <th className="px-3 py-2.5">Slice</th>
              <th className="px-3 py-2.5">Harness / Model</th>
              <th className="px-3 py-2.5">Phase</th>
              <th className="px-3 py-2.5">Verdict</th>
              <th className="px-3 py-2.5 text-right">Duration</th>
              <th className="px-3 py-2.5">Exceptions</th>
              <th className="px-3 py-2.5">Notes</th>
            </tr>
          </thead>
          <tbody>
            {filtered.length === 0 ? (
              <tr>
                <td colSpan={8} className="px-3 py-4 text-[13px] text-[var(--muted)]">
                  {runs.length === 0
                    ? "No runs recorded yet — run mill run record or CI ingest."
                    : "No matching run events."}
                </td>
              </tr>
            ) : (
              filtered.map((r) => {
                const sl = sliceMap.get(r.slice_id);
                const t = formatRunTime(r.created_at);
                const dir = (r.req_diff_direction || "").toLowerCase();
                const hasExc = r.amendments > 0 || r.footprint_findings > 0 || Boolean(r.req_diff_direction);
                return (
                  <tr
                    key={r.id}
                    className="border-b border-[var(--border)] last:border-b-0 hover:bg-[var(--surface-subtle)]"
                  >
                    <td className="px-3 py-2.5 align-top font-mono text-[12px] whitespace-nowrap">
                      <div title={t.full} className="text-[var(--ink)]">
                        {t.short}
                      </div>
                      <div className="text-[var(--muted)]">#{r.id}</div>
                    </td>
                    <td className="px-3 py-2.5 align-top">
                      {sl ? (
                        <button
                          type="button"
                          onClick={() => onOpenSlice(sl)}
                          className="-mx-1.5 -my-0.5 inline-flex min-h-6 cursor-pointer items-center rounded-[4px] bg-transparent px-1.5 py-0.5 font-mono text-[13px] text-[var(--accent)] underline underline-offset-2 hover:bg-[var(--surface-subtle)]"
                        >
                          {r.slice_id}
                        </button>
                      ) : (
                        <span className="font-mono text-[13px]">{r.slice_id}</span>
                      )}
                      {sl?.title && (
                        <div className="max-w-[200px] truncate text-[12px] text-[var(--muted)]" title={sl.title}>
                          {sl.title}
                        </div>
                      )}
                    </td>
                    <td className="px-3 py-2.5 align-top text-[13px]">
                      <div>
                        {r.harness}
                        {r.actor ? <span className="text-[var(--muted)]"> via {r.actor}</span> : null}
                      </div>
                      {r.model && (
                        <div className="font-mono text-[12px] text-[var(--muted)]">{r.model}</div>
                      )}
                    </td>
                    <td className="px-3 py-2.5 align-top text-[13px]">{r.phase}</td>
                    <td className="px-3 py-2.5 align-top">
                      <VerdictBadge verdict={r.verdict} />
                    </td>
                    <td className="px-3 py-2.5 align-top text-right font-mono text-[13px] whitespace-nowrap">
                      {formatDuration(r.duration_sec)}
                    </td>
                    <td className="px-3 py-2.5 align-top">
                      {!hasExc ? (
                        <span className="text-[var(--muted)]">—</span>
                      ) : (
                        <div className="flex flex-wrap gap-1 font-mono text-[12px]">
                          {r.footprint_findings > 0 && (
                            <span
                              title="Files modified outside the locked IntentGate footprint"
                              className="rounded bg-[var(--red-bg)] px-1.5 py-0.5 text-[var(--red)]"
                            >
                              {plural(r.footprint_findings, "finding", "findings")}
                            </span>
                          )}
                          {r.amendments > 0 && (
                            <span
                              title="Mid-slice plan or intent-lock scope changes"
                              className="rounded bg-[var(--amber-bg)] px-1.5 py-0.5 text-[var(--amber)]"
                            >
                              {plural(r.amendments, "amendment", "amendments")}
                            </span>
                          )}
                          {r.req_diff_direction && (
                            <span
                              className={cn(
                                "rounded px-1.5 py-0.5",
                                dir === "breaking" || dir === "loosening"
                                  ? "bg-[var(--red-bg)] text-[var(--red)]"
                                  : "bg-[var(--surface-subtle)] text-[var(--muted)]"
                              )}
                            >
                              {r.req_diff_direction}
                            </span>
                          )}
                        </div>
                      )}
                    </td>
                    <td className="max-w-[280px] px-3 py-2.5 align-top text-[13px] break-words text-[var(--muted)]">
                      <div>{r.notes || "—"}</div>
                      {(r.evidence?.length ?? 0) > 0 && (
                        sl ? (
                          <button
                            type="button"
                            onClick={() => onOpenSlice(sl)}
                            className="mt-1 -mx-1 inline-flex min-h-6 cursor-pointer items-center rounded-[4px] bg-transparent px-1 font-mono text-[11px] text-[var(--accent)] underline underline-offset-2 hover:bg-[var(--surface-subtle)]"
                          >
                            {plural(r.evidence!.length, "proof link", "proof links")}
                          </button>
                        ) : (
                          <div className="mt-1 font-mono text-[11px] text-[var(--muted)]">
                            {plural(r.evidence!.length, "proof link", "proof links")}
                          </div>
                        )
                      )}
                    </td>
                  </tr>
                );
              })
            )}
          </tbody>
        </table>
      </div>
    </div>
  );
}
