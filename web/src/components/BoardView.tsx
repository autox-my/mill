import { useEffect, useRef, useState } from "react";
import * as Collapsible from "@radix-ui/react-collapsible";
import { ChevronRight } from "lucide-react";
import type { QuickFilter, Slice, SliceState } from "@/types/mill";
import { formatLease, formatState, isLeaseExpired, plural, riskRank, urgencyRank } from "@/lib/format";
import { RiskBadge, VerdictBadge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

interface LaneDef {
  key: string;
  title: string;
  states: SliceState[];
  highlight?: boolean;
}

const PRIMARY_LANES: LaneDef[] = [
  { key: "progress", title: "In progress", states: ["claimed", "red"] },
  { key: "verify", title: "Verify & review", states: ["green", "in_review"] },
  { key: "human", title: "Ready for human", states: ["ready_for_human"], highlight: true },
];

const SECONDARY_LANES: LaneDef[] = [
  { key: "backlog", title: "Backlog", states: ["spec", "locked"] },
  { key: "merged", title: "Merged", states: ["merged"] },
];

export function matchesQuickFilter(sl: Slice, qf: QuickFilter, isSnapshot: boolean): boolean {
  if (!qf) return true;
  if (qf === "ready_for_human") return sl.state === "ready_for_human";
  if (qf === "high_risk") return (sl.risk || "low") === "high" && sl.state !== "merged";
  if (qf === "expired") return isLeaseExpired(sl, isSnapshot) && sl.state !== "merged";
  return true;
}

export function matchesSliceFilter(sl: Slice, repo: string, query: string, isSnapshot: boolean): boolean {
  if (repo && sl.repo !== repo) return false;
  if (!query) return true;
  const hay = [
    sl.id,
    sl.title,
    sl.repo,
    sl.owner,
    sl.branch,
    sl.risk,
    sl.state,
    formatState(sl.state),
    sl.last_verdict,
    isLeaseExpired(sl, isSnapshot) ? "expired" : "",
    ...(sl.claims ?? []),
  ]
    .filter(Boolean)
    .join(" ")
    .toLowerCase();
  return hay.includes(query);
}

interface BoardViewProps {
  slices: Slice[];
  repoFilter: string;
  searchQuery: string;
  quickFilter: QuickFilter;
  isSnapshot: boolean;
  openSecondary: Record<string, boolean>;
  onToggleSecondary: (key: string, open: boolean) => void;
  onQuickFilterChange: (next: QuickFilter) => void;
  onOpenSlice: (sl: Slice) => void;
  onAnnounce: (msg: string) => void;
}

const COLD_START_CMD = 'mill slice create --id S-01 --repo org/repo --title "Bootstrap"';

export function BoardView({
  slices,
  repoFilter,
  searchQuery,
  quickFilter,
  isSnapshot,
  openSecondary,
  onToggleSecondary,
  onQuickFilterChange,
  onOpenSlice,
  onAnnounce,
}: BoardViewProps) {
  const [coldCopyLabel, setColdCopyLabel] = useState("Copy");
  const coldCopyTimerRef = useRef<number | null>(null);

  useEffect(() => {
    return () => {
      if (coldCopyTimerRef.current !== null) window.clearTimeout(coldCopyTimerRef.current);
    };
  }, []);

  const q = searchQuery.trim().toLowerCase();
  const sliceMap = new Map(slices.map((s) => [s.id, s]));
  const baseVisible = slices.filter((sl) => matchesSliceFilter(sl, repoFilter, q, isSnapshot));
  const visible = baseVisible.filter((sl) => matchesQuickFilter(sl, quickFilter, isSnapshot));
  const hasFilters = Boolean(repoFilter || q || quickFilter);

  const readyCount = baseVisible.filter((s) => s.state === "ready_for_human").length;
  const highRiskCount = baseVisible.filter((s) => (s.risk || "low") === "high" && s.state !== "merged").length;
  const expiredCount = baseVisible.filter((s) => isLeaseExpired(s, isSnapshot) && s.state !== "merged").length;
  const activeCount = baseVisible.filter((s) => s.state !== "merged").length;

  const toggleQuick = (key: QuickFilter) => {
    const next: QuickFilter = key && quickFilter !== key ? key : "";
    onQuickFilterChange(next);
    const nextCount = baseVisible.filter((sl) => matchesQuickFilter(sl, next, isSnapshot)).length;
    const label =
      next === "ready_for_human"
        ? "ready for human"
        : next === "high_risk"
          ? "high risk"
          : next === "expired"
            ? "expired leases"
            : "all slices";
    onAnnounce(`Filter: ${label} (${plural(nextCount, "slice", "slices")})`);
  };

  const handleCopyColdStart = async () => {
    try {
      await navigator.clipboard.writeText(COLD_START_CMD);
      setColdCopyLabel("Copied");
      onAnnounce("Copied slice create command");
    } catch {
      setColdCopyLabel("Copy failed");
      onAnnounce("Failed to copy slice create command");
    }
    if (coldCopyTimerRef.current !== null) window.clearTimeout(coldCopyTimerRef.current);
    coldCopyTimerRef.current = window.setTimeout(() => setColdCopyLabel("Copy"), 1400);
  };

  return (
    <div className="space-y-3">
      {/* Exception-first triage bar */}
      <div
        id="exception-bar"
        aria-label="Board status summary"
        className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--radius)] border border-[var(--border)] bg-[var(--surface)] px-3 py-2"
      >
        <div className="flex flex-wrap items-center gap-2">
          <ExcPill
            label="ready for human"
            count={readyCount}
            tone={readyCount > 0 ? "accent" : "neutral"}
            pressed={quickFilter === "ready_for_human"}
            onClick={() => toggleQuick("ready_for_human")}
          />
          <ExcPill
            label="high risk"
            count={highRiskCount}
            tone={highRiskCount > 0 ? "danger" : "neutral"}
            pressed={quickFilter === "high_risk"}
            onClick={() => toggleQuick("high_risk")}
          />
          <ExcPill
            label={expiredCount === 1 ? "expired lease" : "expired leases"}
            count={expiredCount}
            tone={expiredCount > 0 ? "warn" : "neutral"}
            pressed={quickFilter === "expired"}
            onClick={() => toggleQuick("expired")}
          />
          <ExcPill
            label={`All (${activeCount} active)`}
            count={null}
            tone="neutral"
            pressed={quickFilter === ""}
            onClick={() => toggleQuick("")}
          />
        </div>
        {(repoFilter || q) && (
          <div className="flex items-center gap-2 font-mono text-[12px] text-[var(--muted)]">
            {repoFilter && <span>Repo: {repoFilter}</span>}
            {q && <span>Match: &ldquo;{searchQuery.trim()}&rdquo;</span>}
          </div>
        )}
      </div>

      {/* Cold-start onboarding hint when DB has zero slices */}
      {slices.length === 0 && (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--radius)] border border-[var(--border)] bg-[var(--surface)] px-4 py-2.5 text-[13px] text-[var(--muted)]">
          <span>
            No slices recorded yet. Create your first slice with{" "}
            <code className="rounded bg-[var(--surface-subtle)] px-1.5 py-0.5 font-mono text-[12px] text-[var(--ink)]">
              {COLD_START_CMD}
            </code>
            .
          </span>
          <Button variant="ghost" size="sm" onClick={handleCopyColdStart}>
            {coldCopyLabel}
          </Button>
        </div>
      )}

      {/* Primary 3-column left-to-right Kanban flow */}
      <div
        id="board-grid"
        className="grid grid-cols-1 gap-3.5 md:grid-cols-[repeat(2,minmax(220px,1fr))_minmax(280px,1.25fr)]"
      >
        {PRIMARY_LANES.map((laneDef) => {
          const allInLane = slices.filter((sl) => laneDef.states.includes(sl.state));
          const items = visible
            .filter((sl) => laneDef.states.includes(sl.state))
            .sort((a, b) =>
              laneDef.key === "human"
                ? riskRank(b.risk) - riskRank(a.risk)
                : urgencyRank(b, isSnapshot) - urgencyRank(a, isSnapshot)
            );
          const headingId = `lane-title-${laneDef.key}`;
          return (
            <section
              key={laneDef.key}
              aria-labelledby={headingId}
              className={cn(
                "flex flex-col gap-2.5 rounded-[var(--radius)] border bg-[var(--surface-subtle)] p-2.5",
                items.length === 0 ? "min-h-[112px]" : "min-h-[180px]",
                laneDef.highlight ? "border-[var(--accent)]" : "border-[var(--border)]"
              )}
            >
              <div className="flex items-baseline justify-between px-1 pt-0.5">
                <h2 id={headingId} className="m-0 text-[15px] font-semibold text-[var(--ink)]">
                  {laneDef.title}
                </h2>
                <span className="text-[13px] text-[var(--muted)]">{items.length}</span>
              </div>
              {items.length === 0 ? (
                <p className="px-1 py-2 text-[13px] text-[var(--muted)]">
                  {hasFilters && allInLane.length > 0
                    ? `No matching slices (${allInLane.length} hidden by filters)`
                    : laneDef.key === "human"
                      ? "All clear — nothing waiting"
                      : "No slices"}
                </p>
              ) : (
                items.map((sl) => (
                  <SliceCard
                    key={sl.id}
                    slice={sl}
                    sliceMap={sliceMap}
                    isSnapshot={isSnapshot}
                    inHumanLane={Boolean(laneDef.highlight)}
                    onClick={() => onOpenSlice(sl)}
                  />
                ))
              )}
            </section>
          );
        })}
      </div>

      {/* Collapsible secondary lanes (Backlog, Merged) */}
      <div id="board-secondary" className="grid gap-2.5">
        {SECONDARY_LANES.map((laneDef) => {
          const allInLane = slices.filter((sl) => laneDef.states.includes(sl.state));
          const items = visible.filter((sl) => laneDef.states.includes(sl.state));
          const isOpen = Boolean(openSecondary[laneDef.key]);
          const hiddenCount = hasFilters ? allInLane.length - items.length : 0;
          return (
            <Collapsible.Root
              key={laneDef.key}
              open={isOpen}
              onOpenChange={(next) => onToggleSecondary(laneDef.key, next)}
              className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--surface-subtle)]"
            >
              <Collapsible.Trigger className="flex w-full cursor-pointer items-center justify-between px-3.5 py-2.5 text-left text-[14px] font-semibold text-[var(--ink)] select-none">
                <span className="inline-flex items-center gap-2">
                  <ChevronRight
                    className={cn(
                      "h-4 w-4 text-[var(--muted)] transition-transform duration-150 ease-out",
                      isOpen && "rotate-90"
                    )}
                    aria-hidden="true"
                  />
                  <span>{laneDef.title}</span>
                </span>
                <span className="text-[13px] font-normal text-[var(--muted)]">
                  {plural(items.length, "slice", "slices")}
                  {hiddenCount > 0 ? ` (${hiddenCount} hidden)` : ""}
                </span>
              </Collapsible.Trigger>
              <Collapsible.Content className="px-3 pb-3">
                {items.length === 0 ? (
                  <p className="px-1 py-1 text-[13px] text-[var(--muted)]">
                    {hiddenCount > 0
                      ? `No matching slices (${hiddenCount} hidden by filters)`
                      : "No slices"}
                  </p>
                ) : (
                  <div className="grid grid-cols-[repeat(auto-fill,minmax(260px,1fr))] gap-2.5">
                    {items.map((sl) => (
                      <SliceCard
                        key={sl.id}
                        slice={sl}
                        sliceMap={sliceMap}
                        isSnapshot={isSnapshot}
                        inHumanLane={false}
                        onClick={() => onOpenSlice(sl)}
                      />
                    ))}
                  </div>
                )}
              </Collapsible.Content>
            </Collapsible.Root>
          );
        })}
      </div>
    </div>
  );
}

function ExcPill({
  label,
  count,
  tone,
  pressed,
  onClick,
}: {
  label: string;
  count: number | null;
  tone: "neutral" | "accent" | "warn" | "danger";
  pressed: boolean;
  onClick: () => void;
}) {
  const toneClass =
    tone === "accent"
      ? "bg-[color-mix(in_srgb,var(--accent)_12%,var(--surface))] text-[var(--accent)]"
      : tone === "danger"
        ? "bg-[var(--red-bg)] text-[var(--red)]"
        : tone === "warn"
          ? "bg-[var(--amber-bg)] text-[var(--amber)]"
          : "bg-[var(--surface-subtle)] text-[var(--muted)]";

  return (
    <button
      type="button"
      aria-pressed={pressed}
      onClick={onClick}
      className={cn(
        "inline-flex cursor-pointer items-baseline gap-1.5 rounded-[5px] border px-2.5 py-1 text-[13px] transition-[border-color,background-color,transform] duration-150 ease-out active:scale-[0.97]",
        toneClass,
        pressed
          ? "border-[var(--accent)] shadow-[inset_0_0_0_1px_var(--accent)]"
          : "border-transparent hover:border-[var(--border)]"
      )}
    >
      {count !== null && <strong className="font-semibold text-current">{count}</strong>}
      <span>{label}</span>
    </button>
  );
}

function SliceCard({
  slice,
  sliceMap,
  isSnapshot,
  inHumanLane,
  onClick,
}: {
  slice: Slice;
  sliceMap: Map<string, Slice>;
  isSnapshot: boolean;
  inHumanLane: boolean;
  onClick: () => void;
}) {
  const risk = slice.risk || "low";
  const isHighRisk = risk === "high";
  const lease = formatLease(slice, isSnapshot);
  const metaText = [slice.repo, ...(slice.claims ?? [])].filter(Boolean).join(" · ");
  const unmetNeeds = (slice.needs ?? []).filter((dep) => sliceMap.get(dep)?.state !== "merged");

  return (
    <button
      type="button"
      data-slice-id={slice.id}
      onClick={onClick}
      aria-label={`${slice.id}: ${slice.title}. ${risk} risk, verdict ${slice.last_verdict || "pending"}, ${formatState(slice.state)}, ${lease.text}`}
      className={cn(
        "grid w-full cursor-pointer gap-1.5 rounded-[6px] border p-3 text-left transition-[border-color,transform] duration-150 ease-out hover:-translate-y-[1px] hover:border-[var(--accent)] active:scale-[0.99]",
        isHighRisk
          ? inHumanLane
            ? "high-risk-beam border-[var(--red)] bg-[color-mix(in_srgb,var(--surface)_90%,var(--red))]"
            : "border-[var(--red)] bg-[color-mix(in_srgb,var(--surface)_94%,var(--red))]"
          : "border-[var(--border)] bg-[var(--surface)]"
      )}
    >
      <div className="flex flex-wrap items-center justify-between gap-1.5">
        <span className="font-mono text-[13px] font-medium whitespace-nowrap text-[var(--ink)]">
          {slice.id}
        </span>
        <span className="inline-flex items-center gap-1.5">
          {(risk === "medium" || risk === "high") && <RiskBadge risk={risk} />}
          {slice.last_verdict && slice.last_verdict !== "pending" && (
            <VerdictBadge verdict={slice.last_verdict} />
          )}
        </span>
      </div>
      <div className="min-w-0 break-words font-medium text-[var(--ink)]">{slice.title}</div>
      {slice.block_reason && (
        <div className="min-w-0 truncate rounded bg-[var(--amber-bg)] px-2 py-0.5 text-[12px] font-medium text-[var(--amber)]" title={slice.block_reason}>
          Blocked: {slice.block_reason}
        </div>
      )}
      {unmetNeeds.length > 0 && (
        <div className="flex flex-wrap gap-1 font-mono text-[11px]">
          <span className="rounded bg-[var(--surface-subtle)] px-1.5 py-0.5 text-[var(--muted)]">
            needs {unmetNeeds.join(", ")}
          </span>
        </div>
      )}
      {metaText && (
        <div className="min-w-0 break-words font-mono text-[12px] text-[var(--muted)]">
          {metaText}
        </div>
      )}
      <div
        className={cn(
          "min-w-0 break-words text-[13px]",
          lease.level === "expired"
            ? "font-medium text-[var(--red)]"
            : lease.level === "warn"
              ? "text-[var(--amber)]"
              : "text-[var(--muted)]"
        )}
      >
        {formatState(slice.state)} · {lease.text}
      </div>
    </button>
  );
}
