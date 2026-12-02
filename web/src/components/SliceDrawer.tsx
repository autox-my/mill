import { useEffect, useRef, useState } from "react";
import type { RunEvent, Slice } from "@/types/mill";
import { apiFetch } from "@/lib/api";
import { formatDuration, formatLease, formatRunTime, formatState, plural } from "@/lib/format";
import { RiskBadge, VerdictBadge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Sheet, SheetClose, SheetContent, SheetDescription, SheetTitle } from "@/components/ui/sheet";
import { cn } from "@/lib/utils";

interface SliceDrawerProps {
  slice: Slice | null;
  allSlices: Slice[];
  allRuns: RunEvent[];
  isSnapshot: boolean;
  pollTick: number;
  onOpenSlice: (sl: Slice) => void;
  onClose: () => void;
  onAnnounce: (msg: string) => void;
}

export function SliceDrawer({
  slice,
  allSlices,
  allRuns,
  isSnapshot,
  pollTick,
  onOpenSlice,
  onClose,
  onAnnounce,
}: SliceDrawerProps) {
  const sliceMap = new Map(allSlices.map((s) => [s.id, s]));
  const [runs, setRuns] = useState<RunEvent[]>([]);
  const [loading, setLoading] = useState(false);
  const [loadErr, setLoadErr] = useState<string | null>(null);
  const [staleErr, setStaleErr] = useState<string | null>(null);
  const sliceId = slice?.id ?? null;

  const loadRuns = async (id: string, isBackground: boolean) => {
    if (isSnapshot) {
      setRuns(allRuns.filter((r) => r.slice_id === id).slice(0, 50));
      setLoadErr(null);
      setStaleErr(null);
      return;
    }
    if (!isBackground) {
      setLoading(true);
      setLoadErr(null);
    }
    try {
      const data = await apiFetch<RunEvent[]>(`/runs?slice_id=${encodeURIComponent(id)}&limit=50`);
      setRuns(data ?? []);
      setLoadErr(null);
      setStaleErr(null);
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Failed to load runs";
      if (isBackground) {
        setStaleErr(msg);
      } else {
        setLoadErr(msg);
      }
    } finally {
      if (!isBackground) setLoading(false);
    }
  };

  useEffect(() => {
    if (!sliceId) return;
    void loadRuns(sliceId, false);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [sliceId, isSnapshot]);

  useEffect(() => {
    if (!sliceId || pollTick === 0 || isSnapshot) return;
    void loadRuns(sliceId, true);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [pollTick]);

  const risk = slice?.risk || "low";
  const isHighRisk = risk === "high";
  const lease = slice ? formatLease(slice, isSnapshot) : null;
  const hasBranch = Boolean(slice?.branch);
  const isMerged = slice?.state === "merged";
  const isReady = slice?.state === "ready_for_human";

  const checkoutCmd = hasBranch
    ? isReady
      ? `git fetch && git checkout ${slice!.branch} && ./scripts/check.sh`
      : `git fetch && git checkout ${slice!.branch}`
    : "No branch recorded for this slice";
  const claimCmd = slice ? `mill slice claim --id ${slice.id} --owner "$USER" --ttl 30m` : "";

  return (
    <Sheet open={Boolean(slice)} onOpenChange={(open) => !open && onClose()}>
      {slice && (
        <SheetContent>
            <div className="flex shrink-0 items-start justify-between gap-3 border-b border-[var(--border)] bg-[var(--surface)] px-6 py-4">
              <div className="min-w-0">
                <SheetTitle className="m-0 font-mono text-[18px] font-semibold text-[var(--ink)]">
                  {slice.id}
                </SheetTitle>
                <SheetDescription className="mt-1 break-words text-[14px] text-[var(--muted)]">
                  {slice.title}
                </SheetDescription>
              </div>
              <SheetClose asChild>
                <Button variant="ghost" size="sm" aria-label="Close details" className="shrink-0">
                  Close
                </Button>
              </SheetClose>
            </div>

            <div className="min-h-0 flex-1 overflow-y-auto overflow-x-hidden p-6">
              <div className="grid min-w-0 grid-cols-1 gap-4 [&>*]:min-w-0">
              {/* Ratification brief banner */}
              <div
                className={cn(
                  "flex min-w-0 flex-wrap items-center justify-between gap-2 rounded-[6px] border px-3.5 py-3",
                  isHighRisk
                    ? "border-[var(--red)] bg-[var(--red-bg)]"
                    : "border-[var(--border)] bg-[var(--surface-subtle)]"
                )}
              >
                <div className="flex flex-wrap items-center gap-2">
                  <VerdictBadge verdict={slice.last_verdict} />
                  <RiskBadge risk={risk} />
                  <span className="font-mono text-[13px]">{formatState(slice.state)}</span>
                </div>
                <span
                  className={cn(
                    "min-w-0 break-words text-[13px]",
                    isHighRisk
                      ? "font-medium text-[var(--red)]"
                      : slice.block_reason
                        ? "font-medium text-[var(--amber)]"
                        : "text-[var(--muted)]"
                  )}
                >
                  {slice.block_reason
                    ? `Blocked: ${slice.block_reason}`
                    : isHighRisk
                      ? "High merge risk — review diff and run check.sh in Git before ratifying."
                      : isReady
                        ? "Ready for human ratification in Git."
                        : lease?.text}
                </span>
              </div>

              {/* Metadata */}
              <dl className="m-0 grid min-w-0 grid-cols-[110px_minmax(0,1fr)] gap-x-3 gap-y-2 rounded-[6px] bg-[var(--surface-subtle)] p-3 text-[13px]">
                <dt className="text-[var(--muted)]">Repository</dt>
                <dd className="m-0 min-w-0 break-words font-mono">{slice.repo}</dd>
                <dt className="text-[var(--muted)]">Branch</dt>
                <dd className="m-0 flex min-w-0 flex-wrap items-center justify-between gap-2 break-words font-mono">
                  <span className="min-w-0 break-all">{slice.branch || "—"}</span>
                  {hasBranch && (
                    <InlineCopyButton
                      copyText={slice.branch!}
                      label="Copy"
                      ariaLabel={`Copy branch ${slice.branch}`}
                      onAnnounce={onAnnounce}
                    />
                  )}
                </dd>
                <dt className="text-[var(--muted)]">Intent lock</dt>
                <dd className="m-0 min-w-0 break-all font-mono">{slice.intent_lock || "—"}</dd>
                <dt className="text-[var(--muted)]">Claims</dt>
                <dd className="m-0 min-w-0 break-words font-mono">{(slice.claims ?? []).join(", ") || "—"}</dd>
                {(slice.needs?.length ?? 0) > 0 && (
                  <>
                    <dt className="text-[var(--muted)]">Needs</dt>
                    <dd className="m-0 flex min-w-0 flex-wrap items-center gap-1.5 font-mono">
                      {(slice.needs ?? []).map((depId) => {
                        const dep = sliceMap.get(depId);
                        const met = dep?.state === "merged";
                        return dep ? (
                          <button
                            key={depId}
                            type="button"
                            onClick={() => onOpenSlice(dep)}
                            className={cn(
                              "cursor-pointer rounded px-1.5 py-0.5 text-[12px] underline underline-offset-2",
                              met
                                ? "bg-[var(--green-bg)] text-[var(--green)]"
                                : "bg-[var(--amber-bg)] text-[var(--amber)]"
                            )}
                          >
                            {depId} ({met ? "merged" : dep.state})
                          </button>
                        ) : (
                          <span key={depId} className="rounded bg-[var(--surface)] px-1.5 py-0.5 text-[12px] text-[var(--muted)]">
                            {depId}
                          </span>
                        );
                      })}
                    </dd>
                  </>
                )}
                <dt className="text-[var(--muted)]">Lease</dt>
                <dd className="m-0 min-w-0 break-words font-mono">
                  {lease?.text} (attempt {slice.attempt})
                </dd>
              </dl>

              {/* Unified Git & CLI command bench */}
              <div className="grid min-w-0 grid-cols-1 gap-2" aria-label="Git and CLI commands">
                <CommandRow
                  code={checkoutCmd}
                  copyText={hasBranch ? checkoutCmd : ""}
                  label={isReady ? "Copy review" : "Copy checkout"}
                  primary={hasBranch}
                  disabled={!hasBranch}
                  disabledTitle="No branch recorded for this slice"
                  onAnnounce={onAnnounce}
                />
                {!isReady && (
                  <CommandRow
                    code="./scripts/check.sh"
                    copyText="./scripts/check.sh"
                    label="Copy check.sh"
                    onAnnounce={onAnnounce}
                  />
                )}
                <CommandRow
                  code={claimCmd}
                  copyText={claimCmd}
                  label="Copy claim"
                  primary={!hasBranch && !isMerged}
                  disabled={isMerged}
                  disabledTitle="Slice is already merged"
                  onAnnounce={onAnnounce}
                />
              </div>

              {/* Run timeline */}
              <div className="space-y-2.5">
                <div className="flex items-baseline justify-between">
                  <h3 className="m-0 text-[15px] font-semibold text-[var(--ink)]">Run timeline</h3>
                  {runs.length >= 50 && (
                    <span className="text-[12px] text-[var(--muted)]">Showing latest 50 runs</span>
                  )}
                </div>

                {staleErr && (
                  <div
                    role="alert"
                    className="flex items-center justify-between gap-2 rounded-[6px] border border-[var(--red)] bg-[var(--red-bg)] px-3 py-2 text-[13px] text-[var(--red)]"
                  >
                    <span>Live refresh failed ({staleErr})</span>
                    <Button variant="ghost" size="sm" onClick={() => void loadRuns(slice.id, true)}>
                      Retry
                    </Button>
                  </div>
                )}

                {loading ? (
                  <p className="text-[13px] text-[var(--muted)]">Loading runs…</p>
                ) : loadErr ? (
                  <div className="flex items-center gap-2.5">
                    <p role="alert" className="m-0 text-[13px] text-[var(--red)]">
                      Failed to load runs: {loadErr}
                    </p>
                    <Button variant="ghost" size="sm" onClick={() => void loadRuns(slice.id, false)}>
                      Retry
                    </Button>
                  </div>
                ) : runs.length === 0 ? (
                  <p className="text-[13px] text-[var(--muted)]">No runs recorded for this slice.</p>
                ) : (
                  <div className="grid min-w-0 grid-cols-1 gap-2">
                    {runs.map((r) => {
                      const t = formatRunTime(r.created_at);
                      return (
                        <div
                          key={r.id}
                          className="grid min-w-0 gap-1 rounded-[6px] border border-[var(--border)] px-3 py-2.5"
                        >
                          <div className="flex min-w-0 flex-wrap items-center justify-between gap-2">
                            <span className="min-w-0 break-words font-mono text-[13px]">
                              #{r.id} · {r.harness}
                              {r.actor ? ` via ${r.actor}` : ""} ({r.phase})
                            </span>
                            <div className="flex shrink-0 items-center gap-2">
                              <span title={t.full} className="font-mono text-[12px] text-[var(--muted)]">
                                {t.short}
                              </span>
                              <VerdictBadge verdict={r.verdict} />
                            </div>
                          </div>
                          <div className="flex min-w-0 flex-wrap gap-x-3 gap-y-1 text-[12px] text-[var(--muted)]">
                            <span className="font-mono">{formatDuration(r.duration_sec)}</span>
                            {r.model && <span className="font-mono">{r.model}</span>}
                            {r.amendments > 0 && (
                              <span className="text-[var(--amber)]">
                                {plural(r.amendments, "amendment", "amendments")}
                              </span>
                            )}
                            {r.footprint_findings > 0 && (
                              <span className="text-[var(--red)]">
                                {plural(r.footprint_findings, "finding", "findings")}
                              </span>
                            )}
                            {r.req_diff_direction && (
                              <span className="font-mono">req diff: {r.req_diff_direction}</span>
                            )}
                          </div>
                          {r.notes && (
                            <div className="min-w-0 break-words [overflow-wrap:anywhere] text-[13px]">
                              {r.notes}
                            </div>
                          )}
                          {(r.evidence?.length ?? 0) > 0 && (
                            <div className="mt-0.5 flex min-w-0 flex-wrap items-center gap-1.5 font-mono text-[12px]">
                              {(r.evidence ?? []).map((item) =>
                                /^https?:\/\//i.test(item) ? (
                                  <a
                                    key={item}
                                    href={item}
                                    target="_blank"
                                    rel="noopener noreferrer"
                                    className="max-w-full truncate rounded border border-[var(--border)] bg-[var(--surface-subtle)] px-1.5 py-0.5 text-[var(--accent)] underline underline-offset-2 hover:border-[var(--accent)]"
                                  >
                                    {item}
                                  </a>
                                ) : (
                                  <span
                                    key={item}
                                    className="max-w-full truncate rounded border border-[var(--border)] bg-[var(--surface-subtle)] px-1.5 py-0.5 text-[var(--muted)]"
                                    title={item}
                                  >
                                    {item}
                                  </span>
                                )
                              )}
                            </div>
                          )}
                        </div>
                      );
                    })}
                  </div>
                )}
              </div>
              </div>
            </div>
          </SheetContent>
      )}
    </Sheet>
  );
}

function InlineCopyButton({
  copyText,
  label,
  ariaLabel,
  onAnnounce,
}: {
  copyText: string;
  label: string;
  ariaLabel: string;
  onAnnounce: (msg: string) => void;
}) {
  const [btnLabel, setBtnLabel] = useState(label);
  const timerRef = useRef<number | null>(null);

  useEffect(() => {
    setBtnLabel(label);
    return () => {
      if (timerRef.current !== null) window.clearTimeout(timerRef.current);
    };
  }, [label]);

  const handleCopy = async () => {
    try {
      if (!navigator.clipboard?.writeText) throw new Error("unavailable");
      await navigator.clipboard.writeText(copyText);
      setBtnLabel("Copied");
      onAnnounce(`${ariaLabel}: Copied`);
    } catch {
      setBtnLabel("Copy failed");
      onAnnounce(`${ariaLabel}: Copy failed`);
    }
    if (timerRef.current !== null) window.clearTimeout(timerRef.current);
    timerRef.current = window.setTimeout(() => setBtnLabel(label), 1400);
  };

  return (
    <Button
      variant="ghost"
      size="sm"
      aria-label={ariaLabel}
      onClick={handleCopy}
      className="h-6 shrink-0 px-2 text-[12px]"
    >
      {btnLabel}
    </Button>
  );
}

function CommandRow({
  code,
  copyText,
  label,
  primary = false,
  disabled = false,
  disabledTitle,
  onAnnounce,
}: {
  code: string;
  copyText: string;
  label: string;
  primary?: boolean;
  disabled?: boolean;
  disabledTitle?: string;
  onAnnounce: (msg: string) => void;
}) {
  const [btnLabel, setBtnLabel] = useState(label);
  const codeRef = useRef<HTMLElement>(null);
  const timerRef = useRef<number | null>(null);

  useEffect(() => {
    setBtnLabel(label);
    return () => {
      if (timerRef.current !== null) window.clearTimeout(timerRef.current);
    };
  }, [label]);

  const handleCopy = async () => {
    if (disabled || !copyText) return;
    try {
      if (!navigator.clipboard?.writeText) throw new Error("unavailable");
      await navigator.clipboard.writeText(copyText);
      setBtnLabel("Copied");
      onAnnounce(`${label}: Copied`);
    } catch {
      if (codeRef.current) {
        const range = document.createRange();
        range.selectNodeContents(codeRef.current);
        const sel = window.getSelection();
        sel?.removeAllRanges();
        sel?.addRange(range);
      }
      setBtnLabel("Select & copy");
      onAnnounce(`${label}: Clipboard unavailable, command selected`);
    }
    if (timerRef.current !== null) window.clearTimeout(timerRef.current);
    timerRef.current = window.setTimeout(() => setBtnLabel(label), 1400);
  };

  return (
    <div className="flex min-w-0 items-center justify-between gap-2.5 rounded-[6px] border border-[var(--border)] bg-[var(--bg)] px-2.5 py-1.5">
      <code
        ref={codeRef}
        className="min-w-0 flex-1 overflow-x-auto font-mono text-[12px] whitespace-nowrap text-[var(--ink)]"
      >
        {code}
      </code>
      <Button
        variant={primary ? "primary" : "ghost"}
        size="sm"
        disabled={disabled}
        title={disabled ? disabledTitle : undefined}
        onClick={handleCopy}
        className="shrink-0"
      >
        {btnLabel}
      </Button>
    </div>
  );
}
