import { useEffect, useRef, useState, type ReactNode } from "react";
import * as Collapsible from "@radix-ui/react-collapsible";
import { AlertTriangle, ArrowRight, CheckCircle2, ChevronRight, CircleDot, Clock, FolderGit2, Link2, ShieldCheck, UserCheck } from "lucide-react";
import type { FactoryPulse, HeatmapBucket, QuickFilter, Slice, SliceState, StatsSummary } from "@/types/mill";
import { formatLease, formatState, isLeaseExpired, plural, riskRank, urgencyRank } from "@/lib/format";
import { RiskBadge, VerdictBadge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

interface LaneDef {
  key: string;
  title: string;
  states: SliceState[];
  highlight?: boolean;
  icon?: typeof CircleDot;
}

const PRIMARY_LANES: LaneDef[] = [
  { key: "progress", title: "In progress", states: ["claimed", "red"], icon: CircleDot },
  { key: "verify", title: "Verify & review", states: ["green", "in_review"], icon: ShieldCheck },
  { key: "human", title: "Ready for human", states: ["ready_for_human"], highlight: true, icon: UserCheck },
];

const PRIMARY_STATES = new Set<SliceState>(PRIMARY_LANES.flatMap((l) => l.states));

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
    sl.kind,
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
  stats: StatsSummary | null;
  repoFilter: string;
  searchQuery: string;
  quickFilter: QuickFilter;
  isSnapshot: boolean;
  openSecondary: Record<string, boolean>;
  filterControls?: ReactNode;
  onToggleSecondary: (key: string, open: boolean) => void;
  onQuickFilterChange: (next: QuickFilter) => void;
  onOpenSlice: (sl: Slice) => void;
  onAnnounce: (msg: string) => void;
}

const COLD_START_CMD = 'mill slice create --id S-01 --repo org/repo --title "Bootstrap"';

export function BoardView({
  slices,
  stats,
  repoFilter,
  searchQuery,
  quickFilter,
  isSnapshot,
  openSecondary,
  filterControls,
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
  const inFlightCount = baseVisible.filter((s) => PRIMARY_STATES.has(s.state)).length;
  const backlogCount = baseVisible.filter((s) => s.state === "spec" || s.state === "locked").length;
  const allLabel =
    backlogCount > 0
      ? `All (${inFlightCount} in flight · ${backlogCount} backlog)`
      : `All (${inFlightCount} in flight)`;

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
    <div className="space-y-5">
      <h1 className="sr-only">Slice board</h1>

      {/* Unified single-row Board toolbar: triage pills left, repo & search right */}
      <div
        id="filter-bar"
        role="search"
        aria-label="Filter slices"
        className="flex flex-wrap items-center justify-between gap-2.5 border-b border-[var(--border)] pb-3"
      >
        <div id="exception-bar" aria-label="Board status summary" className="flex flex-wrap items-center gap-1.5">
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
            label={allLabel}
            count={null}
            tone="neutral"
            pressed={quickFilter === ""}
            onClick={() => toggleQuick("")}
          />
        </div>
        {filterControls && (
          <div className="flex min-w-0 flex-1 flex-wrap items-center justify-end gap-2 sm:flex-initial">
            {filterControls}
          </div>
        )}
      </div>

      {/* Compact hairline-divided Factory Pulse strip: Clean Pass Rate (7d) + takeaway/action + 7d Run Heatmap */}
      {stats?.pulse && (
        <FactoryPulseStrip
          pulse={stats.pulse}
          repoFilter={repoFilter}
          sliceMap={sliceMap}
          onOpenSlice={onOpenSlice}
        />
      )}

      {/* Cold-start onboarding hint when DB has zero slices */}
      {slices.length === 0 && (
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--border)] pb-3 text-[13px] text-[var(--muted)]">
          <span>
            No slices recorded yet. Create your first slice with{" "}
            <code className="rounded-[4px] bg-[var(--surface)] px-1.5 py-0.5 font-mono text-[12px] text-[var(--ink)]">
              {COLD_START_CMD}
            </code>
            .
          </span>
          <Button variant="ghost" size="sm" onClick={handleCopyColdStart}>
            {coldCopyLabel}
          </Button>
        </div>
      )}

      {/* Flat hairline-divided 3-column left-to-right Kanban (no outer rounded lane boxes) */}
      <div
        id="board-grid"
        className="grid grid-cols-1 gap-6 md:grid-cols-[repeat(2,minmax(220px,1fr))_minmax(280px,1.2fr)] md:gap-0 md:divide-x md:divide-[var(--border)]"
      >
        {PRIMARY_LANES.map((laneDef, idx) => {
          const allInLane = slices.filter((sl) => laneDef.states.includes(sl.state));
          const items = visible
            .filter((sl) => laneDef.states.includes(sl.state))
            .sort((a, b) =>
              laneDef.key === "human"
                ? riskRank(b.risk) - riskRank(a.risk)
                : urgencyRank(b, isSnapshot) - urgencyRank(a, isSnapshot)
            );
          const headingId = `lane-title-${laneDef.key}`;
          const isHighlighted = Boolean(laneDef.highlight && items.length > 0);
          return (
            <section
              key={laneDef.key}
              aria-labelledby={headingId}
              className={cn(
                "flex min-w-0 flex-col gap-2.5",
                idx === 0 && "md:pr-5",
                idx === 1 && "md:px-5",
                idx === 2 && "md:pl-5"
              )}
            >
              <div
                className={cn(
                  "flex items-baseline justify-between border-b pb-2",
                  isHighlighted ? "border-[var(--accent)]" : "border-[var(--border)]"
                )}
              >
                <h2
                  id={headingId}
                  className={cn(
                    "m-0 inline-flex items-center gap-1.5 text-[13px] font-medium tracking-[-0.01em]",
                    isHighlighted ? "text-[var(--accent)]" : "text-[var(--ink)]"
                  )}
                >
                  {laneDef.icon && <laneDef.icon className="h-3.5 w-3.5 shrink-0 opacity-80" aria-hidden="true" />}
                  <span>{laneDef.title}</span>
                </h2>
                <span className="font-mono text-[12px] text-[var(--muted)]">{items.length}</span>
              </div>
              {items.length === 0 ? (
                hasFilters && allInLane.length > 0 ? (
                  <p className="py-3 text-[13px] text-[var(--muted)]">
                    No matching slices ({allInLane.length} hidden)
                  </p>
                ) : laneDef.key === "human" && slices.length > 0 ? (
                  <InboxZeroCard
                    merged7d={stats?.pulse?.merged_7d ?? 0}
                    cleanPassRate={stats?.pulse?.clean_pass_rate}
                  />
                ) : (
                  <p className="py-3 text-[13px] text-[var(--muted)]">
                    {laneDef.key === "human" ? "All clear — nothing waiting" : "No active slices"}
                  </p>
                )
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

      {/* Hairline-divided secondary drawers (Backlog, Merged) with dense tabular rows */}
      <div id="board-secondary" className="divide-y divide-[var(--border)] border-y border-[var(--border)]">
        {SECONDARY_LANES.map((laneDef) => {
          const allInLane = slices.filter((sl) => laneDef.states.includes(sl.state));
          const items = visible.filter((sl) => laneDef.states.includes(sl.state));
          const isOpen = openSecondary[laneDef.key] ?? (hasFilters && items.length > 0);
          const hiddenCount = hasFilters ? allInLane.length - items.length : 0;
          return (
            <Collapsible.Root
              key={laneDef.key}
              open={isOpen}
              onOpenChange={(next) => onToggleSecondary(laneDef.key, next)}
            >
              <Collapsible.Trigger className="flex w-full cursor-pointer items-center justify-between py-2.5 text-left text-[13px] font-medium text-[var(--ink)] transition-colors hover:text-[var(--accent)] select-none">
                <span className="inline-flex items-center gap-2">
                  <ChevronRight
                    className={cn(
                      "h-3.5 w-3.5 text-[var(--muted)] transition-transform duration-150 ease-out",
                      isOpen && "rotate-90"
                    )}
                    aria-hidden="true"
                  />
                  <span>{laneDef.title}</span>
                </span>
                <span className="font-mono text-[12px] font-normal text-[var(--muted)]">
                  {plural(items.length, "slice", "slices")}
                  {hiddenCount > 0 ? ` · ${hiddenCount} hidden` : ""}
                </span>
              </Collapsible.Trigger>
              <Collapsible.Content className="pb-3">
                {items.length === 0 ? (
                  <p className="py-2 pl-5 text-[13px] text-[var(--muted)]">
                    {hiddenCount > 0
                      ? `No matching slices (${hiddenCount} hidden by filters)`
                      : "No slices"}
                  </p>
                ) : (
                  <div className="divide-y divide-[var(--border)] border-t border-[var(--border)]">
                    {items.map((sl) => {
                      const lease = formatLease(sl, isSnapshot);
                      const risk = sl.risk || "low";
                      const unmet = (sl.needs ?? []).filter((dep) => sliceMap.get(dep)?.state !== "merged");
                      return (
                        <button
                          key={sl.id}
                          type="button"
                          data-slice-id={sl.id}
                          onClick={() => onOpenSlice(sl)}
                          className="flex w-full cursor-pointer flex-wrap items-center justify-between gap-3 px-2 py-2 text-left transition-colors hover:bg-[var(--surface)]"
                        >
                          <div className="flex min-w-0 flex-1 items-baseline gap-3">
                            <span className="shrink-0 font-mono text-[12px] font-medium text-[var(--accent)]">
                              {sl.id}
                            </span>
                            <span className="min-w-0 truncate text-[13px] text-[var(--ink)]">
                              {sl.title}
                            </span>
                            {unmet.length > 0 && (
                              <span className="shrink-0 font-mono text-[11px] text-[var(--amber)]">
                                needs {unmet.join(", ")}
                              </span>
                            )}
                          </div>
                          <div className="flex shrink-0 items-center gap-3 font-mono text-[12px] text-[var(--muted)]">
                            <span className="hidden sm:inline">{sl.repo}</span>
                            {(risk === "medium" || risk === "high") && <RiskBadge risk={risk} />}
                            {sl.last_verdict && sl.last_verdict !== "pending" && (
                              <VerdictBadge verdict={sl.last_verdict} />
                            )}
                            <span>{lease.text}</span>
                          </div>
                        </button>
                      );
                    })}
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
      ? "text-[var(--accent)]"
      : tone === "danger"
        ? "text-[var(--red)]"
        : tone === "warn"
          ? "text-[var(--amber)]"
          : "text-[var(--muted)]";

  return (
    <button
      type="button"
      aria-pressed={pressed}
      onClick={onClick}
      className={cn(
        "inline-flex cursor-pointer items-baseline gap-1.5 rounded-[4px] border px-2 py-1 text-[12px] transition-colors active:scale-[0.98]",
        toneClass,
        pressed
          ? "border-[var(--accent)] bg-[color-mix(in_srgb,var(--accent)_10%,transparent)] text-[var(--ink)]"
          : "border-[var(--border)] hover:border-[var(--border-strong)] hover:bg-[var(--surface)]"
      )}
    >
      {count !== null && <strong className="font-mono font-semibold text-current">{count}</strong>}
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
  const metaText = slice.repo;
  const unmetNeeds = (slice.needs ?? []).filter((dep) => sliceMap.get(dep)?.state !== "merged");

  return (
    <button
      type="button"
      data-slice-id={slice.id}
      onClick={onClick}
      aria-label={`${slice.id}: ${slice.title}. ${risk} risk, verdict ${slice.last_verdict || "pending"}, ${formatState(slice.state)}, ${lease.text}`}
      className={cn(
        "mill-card flex w-full min-w-0 cursor-pointer flex-col gap-1.5 overflow-hidden p-3.5 text-left",
        isHighRisk && inHumanLane && "high-risk-beam !border-[var(--red)]",
        isHighRisk && !inHumanLane && "!border-[var(--red)]"
      )}
    >
      <div className="flex min-w-0 flex-wrap items-center justify-between gap-1.5">
        <span className="inline-flex min-w-0 items-center gap-1.5">
          <span className="font-mono text-[12px] font-medium whitespace-nowrap text-[var(--accent)]">
            {slice.id}
          </span>
          {slice.kind && slice.kind !== "feature" && (
            <span className="rounded-[3px] border border-[var(--border)] bg-[var(--surface-subtle)] px-1.5 py-0.2 font-mono text-[10.5px] font-normal text-[var(--muted)]">
              {slice.kind}
            </span>
          )}
        </span>
        <span className="inline-flex shrink-0 items-center gap-1.5">
          {(risk === "medium" || risk === "high") && <RiskBadge risk={risk} />}
          {slice.last_verdict && slice.last_verdict !== "pending" && (
            <VerdictBadge verdict={slice.last_verdict} />
          )}
        </span>
      </div>
      <div className="min-w-0 break-words text-[14px] font-medium leading-snug text-[var(--ink)]">
        {slice.title}
      </div>
      {slice.block_reason && (
        <div
          className="flex min-w-0 items-center gap-1.5 rounded-[4px] bg-[var(--amber-bg)] px-2 py-0.5 text-[12px] font-medium text-[var(--amber)]"
          title={slice.block_reason}
        >
          <AlertTriangle className="h-3 w-3 shrink-0" aria-hidden="true" />
          <span className="min-w-0 truncate">{slice.block_reason}</span>
        </div>
      )}
      {unmetNeeds.length > 0 && (
        <div className="flex min-w-0 flex-wrap gap-1 font-mono text-[11px]">
          <span className="inline-flex max-w-full items-center gap-1 truncate rounded-[4px] bg-[var(--surface-subtle)] px-1.5 py-0.5 text-[var(--amber)]">
            <Link2 className="h-3 w-3 shrink-0" aria-hidden="true" />
            <span className="truncate">{unmetNeeds.join(", ")}</span>
          </span>
        </div>
      )}
      <div className="mt-1 flex min-w-0 flex-wrap items-center justify-between gap-x-3 gap-y-1 font-mono text-[11.5px] text-[var(--muted)]">
        {metaText && (
          <span title={metaText} className="inline-flex max-w-full min-w-0 items-center gap-1">
            <FolderGit2 className="h-3 w-3 shrink-0 opacity-75" aria-hidden="true" />
            <span className="min-w-0 truncate">{metaText}</span>
          </span>
        )}
        <span
          className={cn(
            "inline-flex shrink-0 items-center gap-1",
            lease.level === "expired"
              ? "font-medium text-[var(--red)]"
              : lease.level === "warn"
                ? "text-[var(--amber)]"
                : "text-[var(--muted)]"
          )}
        >
          <Clock className="h-3 w-3 shrink-0 opacity-75" aria-hidden="true" />
          <span>{lease.text}</span>
        </span>
      </div>
    </button>
  );
}

function FactoryPulseStrip({
  pulse,
  repoFilter,
  sliceMap,
  onOpenSlice,
}: {
  pulse: FactoryPulse;
  repoFilter: string;
  sliceMap: Map<string, Slice>;
  onOpenSlice: (sl: Slice) => void;
}) {
  const rate = pulse.clean_pass_rate;
  const rateTone =
    rate === undefined
      ? "text-[var(--muted)]"
      : rate >= 80
        ? "text-[var(--green)]"
        : rate >= 50
          ? "text-[var(--amber)]"
          : "text-[var(--red)]";

  const statusDot =
    pulse.status === "stalled"
      ? "bg-[var(--red)]"
      : pulse.status === "degraded"
        ? "bg-[var(--amber)]"
        : pulse.status === "healthy"
          ? "bg-[var(--green)]"
          : "bg-[var(--muted)]";

  const nextSlice = pulse.next_action_slice_id ? sliceMap.get(pulse.next_action_slice_id) : undefined;
  const buckets = pulse.heatmap_7d ?? [];

  return (
    <section
      id="factory-pulse"
      aria-label="Factory pulse"
      className="flex flex-col gap-3 border-b border-[var(--border)] pb-3.5 lg:flex-row lg:items-center lg:justify-between lg:gap-x-6"
    >
      {/* Left: Single-source Clean Pass Rate (7d) + plain-English takeaway + next action */}
      <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-5 gap-y-2">
        <div className="flex shrink-0 items-baseline gap-2">
          <span className={cn("font-mono text-[22px] font-semibold tracking-[-0.03em] tabular-nums", rateTone)}>
            {rate === undefined ? "—" : `${Math.round(rate)}%`}
          </span>
          <div className="flex flex-col leading-tight">
            <span className="text-[11.5px] font-medium text-[var(--ink)]">
              Clean Pass Rate
              <span className="ml-1 font-mono text-[11px] font-normal text-[var(--muted)]">
                {repoFilter ? "7d · all repos" : "7d"}
              </span>
            </span>
            <span className="font-mono text-[11px] text-[var(--muted)]">
              {pulse.judged_runs_7d > 0
                ? `${pulse.clean_green_runs_7d}/${pulse.judged_runs_7d} clean`
                : "no runs yet"}
            </span>
          </div>
        </div>

        <div className="flex min-w-0 flex-wrap items-center gap-2 text-[13px] text-[var(--ink)]">
          <span className={cn("h-2 w-2 shrink-0 rounded-full", statusDot)} aria-hidden="true" />
          <span className="min-w-0 break-words text-[var(--muted)]">{pulse.takeaway}</span>
          {nextSlice && (
            <button
              type="button"
              onClick={() => onOpenSlice(nextSlice)}
              className="inline-flex shrink-0 cursor-pointer items-center gap-1 rounded-[4px] border border-[var(--border)] bg-[var(--surface)] px-2 py-0.5 font-mono text-[11.5px] font-medium text-[var(--accent)] transition-colors hover:border-[var(--accent)]"
            >
              <span>Open {nextSlice.id}</span>
              <ArrowRight className="h-3 w-3 shrink-0" aria-hidden="true" />
            </button>
          )}
        </div>
      </div>

      {/* Right: Compact 7-day Run Heatmap */}
      {buckets.length > 0 && (
        <div className="flex shrink-0 items-center gap-2" aria-label="7-day run activity heatmap">
          <span className="font-mono text-[11px] text-[var(--muted)]">7d runs</span>
          <div className="flex items-center gap-1">
            {buckets.map((b) => (
              <HeatmapCell
                key={b.date}
                bucket={b}
                sliceMap={sliceMap}
                onOpenSlice={onOpenSlice}
              />
            ))}
          </div>
        </div>
      )}
    </section>
  );
}

function HeatmapCell({
  bucket,
  sliceMap,
  onOpenSlice,
}: {
  bucket: HeatmapBucket;
  sliceMap: Map<string, Slice>;
  onOpenSlice: (sl: Slice) => void;
}) {
  const total = bucket.green + bucket.red + bucket.other;
  const target = bucket.top_slice_id ? sliceMap.get(bucket.top_slice_id) : undefined;
  const dayNum = bucket.date.slice(8, 10);
  const toneClass =
    bucket.red > 0
      ? "border-[var(--red)] bg-[var(--red-bg)] text-[var(--red)]"
      : bucket.amendments > 0 || bucket.findings > 0 || bucket.other > 0
        ? "border-[var(--amber)] bg-[var(--amber-bg)] text-[var(--amber)]"
        : bucket.green > 0
          ? "border-[var(--green)] bg-[var(--green-bg)] text-[var(--green)]"
          : "border-[var(--border)] bg-[var(--surface-subtle)] text-[var(--muted)]";

  const summary =
    total === 0
      ? `${bucket.date}: no runs`
      : `${bucket.date}: ${bucket.green} green, ${bucket.red} red${bucket.amendments > 0 ? `, ${bucket.amendments} amendments` : ""}${bucket.findings > 0 ? `, ${bucket.findings} findings` : ""}${target ? ` · open ${target.id}` : ""}`;

  if (target) {
    return (
      <button
        type="button"
        title={summary}
        aria-label={summary}
        onClick={() => onOpenSlice(target)}
        className={cn(
          "flex h-6 w-7 cursor-pointer items-center justify-center rounded-[3px] border font-mono text-[11px] font-medium tabular-nums transition-opacity hover:opacity-85",
          toneClass
        )}
      >
        {total}
      </button>
    );
  }

  return (
    <span
      title={summary}
      aria-label={summary}
      className={cn(
        "flex h-6 w-7 items-center justify-center rounded-[3px] border font-mono text-[11px] tabular-nums",
        toneClass
      )}
    >
      {total > 0 ? total : dayNum}
    </span>
  );
}

function InboxZeroCard({
  merged7d,
  cleanPassRate,
}: {
  merged7d: number;
  cleanPassRate?: number;
}) {
  return (
    <div
      id="inbox-zero-card"
      className="flex flex-col gap-1.5 rounded-[6px] border border-[var(--border)] bg-[var(--surface)] p-3.5"
    >
      <div className="flex items-center gap-1.5 text-[13px] font-medium text-[var(--ink)]">
        <CheckCircle2 className="h-4 w-4 shrink-0 text-[var(--accent)]" aria-hidden="true" />
        <span>Inbox Zero</span>
      </div>
      <p className="m-0 text-[12.5px] leading-relaxed text-[var(--muted)]">
        Nothing waiting for human sign-off.{" "}
        <span className="font-mono text-[var(--ink)]">
          {plural(merged7d, "slice", "slices")} merged this week
        </span>
        {cleanPassRate !== undefined ? ` · ${Math.round(cleanPassRate)}% clean pass rate (7d).` : "."}
      </p>
    </div>
  );
}
