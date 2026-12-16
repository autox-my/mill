import { useEffect, useRef, useState } from "react";
import { Activity, AlertTriangle, ArrowLeft, Check, Clock, Copy, FileCheck2, FolderGit2, GitBranch, Link2, Lock, ShieldAlert, Terminal, X } from "lucide-react";
import type { RunEvent, Slice, SliceDiagnosis } from "@/types/mill";
import { apiFetch, fetchSliceDiagnosis } from "@/lib/api";
import { formatDuration, formatLease, formatRunTime, formatState, isLeaseExpired, plural } from "@/lib/format";
import { RiskBadge, VerdictBadge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Sheet, SheetClose, SheetContent, SheetDescription, SheetTitle } from "@/components/ui/sheet";
import { cn } from "@/lib/utils";

interface SliceDrawerProps {
  slice: Slice | null;
  previousSlice?: Slice | null;
  allSlices: Slice[];
  allRuns: RunEvent[];
  isSnapshot: boolean;
  pollTick: number;
  onOpenSlice: (sl: Slice) => void;
  onBack?: () => void;
  onClose: () => void;
  onAnnounce: (msg: string) => void;
}

export function SliceDrawer({
  slice,
  previousSlice = null,
  allSlices,
  allRuns,
  isSnapshot,
  pollTick,
  onOpenSlice,
  onBack,
  onClose,
  onAnnounce,
}: SliceDrawerProps) {
  const sliceMap = new Map(allSlices.map((s) => [s.id, s]));
  const [runs, setRuns] = useState<RunEvent[]>([]);
  const [loading, setLoading] = useState(false);
  const [loadErr, setLoadErr] = useState<string | null>(null);
  const [staleErr, setStaleErr] = useState<string | null>(null);
  const [diagOpen, setDiagOpen] = useState(false);
  const [diagLoading, setDiagLoading] = useState(false);
  const [diagData, setDiagData] = useState<SliceDiagnosis | null>(null);
  const [diagErr, setDiagErr] = useState<string | null>(null);
  const titleRef = useRef<HTMLHeadingElement>(null);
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
    setDiagOpen(false);
    setDiagData(null);
    setDiagErr(null);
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
  const leaseExpired = slice ? isLeaseExpired(slice, isSnapshot) : false;
  const hasBranch = Boolean(slice?.branch);
  const isMerged = slice?.state === "merged";
  const isReady = slice?.state === "ready_for_human";
  const isActivelyLeased = Boolean(slice?.owner) && Boolean(slice?.lease_expires_at) && !leaseExpired && !isMerged;
  const hasFriction =
    !isSnapshot &&
    Boolean(slice) &&
    (slice?.state === "red" ||
      slice?.last_verdict === "RED" ||
      Boolean(slice?.block_reason) ||
      isHighRisk ||
      (leaseExpired && !isMerged) ||
      runs.some((r) => r.verdict === "RED" || r.amendments > 0 || r.footprint_findings > 0));

  const toggleDiagnosis = async () => {
    if (!slice) return;
    if (diagOpen) {
      setDiagOpen(false);
      return;
    }
    setDiagOpen(true);
    if (diagData && diagData.slice_id === slice.id) return;
    setDiagLoading(true);
    setDiagErr(null);
    try {
      const data = await fetchSliceDiagnosis(slice.id);
      setDiagData(data);
      onAnnounce(`Loaded stall diagnosis for ${slice.id}`);
    } catch (err) {
      setDiagErr(err instanceof Error ? err.message : "Failed to load diagnosis");
    } finally {
      setDiagLoading(false);
    }
  };

  const checkoutCmd = hasBranch
    ? isReady
      ? `git fetch && git checkout ${slice!.branch} && ./scripts/check.sh`
      : `git fetch && git checkout ${slice!.branch}`
    : "No branch recorded for this slice";
  const leaseCmd = slice
    ? isActivelyLeased
      ? `mill slice renew --id ${slice.id} --owner "$USER" --ttl 30m`
      : `mill slice claim --id ${slice.id} --owner "$USER" --ttl 30m`
    : "";
  const leaseCmdTitle = leaseExpired
    ? "Take over expired lease"
    : isActivelyLeased
      ? "Renew lease"
      : "Claim lease";

  return (
    <Sheet open={Boolean(slice)} onOpenChange={(open) => !open && onClose()}>
      {slice && (
        <SheetContent
          onOpenAutoFocus={(e) => {
            e.preventDefault();
            titleRef.current?.focus();
          }}
        >
            <div className="flex shrink-0 items-start justify-between gap-3 border-b border-[var(--border)] bg-[var(--surface)] px-6 py-4">
              <div className="min-w-0">
                <div className="flex flex-wrap items-center gap-2">
                  {previousSlice && onBack && (
                    <button
                      type="button"
                      onClick={onBack}
                      className="-ml-1 inline-flex min-h-6 cursor-pointer items-center gap-1 rounded-[4px] bg-transparent px-1.5 font-mono text-[12px] text-[var(--muted)] transition-colors hover:bg-[var(--surface-subtle)] hover:text-[var(--ink)]"
                    >
                      <ArrowLeft className="h-3 w-3 shrink-0" aria-hidden="true" />
                      <span>{previousSlice.id}</span>
                    </button>
                  )}
                  <span className="font-mono text-[12px] font-medium text-[var(--accent)]">
                    {slice.id}
                  </span>
                  {slice.kind && slice.kind !== "feature" && (
                    <span className="rounded-[3px] border border-[var(--border)] bg-[var(--surface-subtle)] px-1.5 py-0.5 font-mono text-[10.5px] text-[var(--muted)]">
                      {slice.kind}
                    </span>
                  )}
                </div>
                <SheetTitle
                  ref={titleRef}
                  tabIndex={-1}
                  className="m-0 mt-1 break-words text-[16px] font-semibold leading-snug text-[var(--ink)] focus:outline-none"
                >
                  {slice.title}
                </SheetTitle>
                <SheetDescription className="sr-only">
                  Slice {slice.id} details, metadata, terminal commands, and run history.
                </SheetDescription>
              </div>
              <SheetClose asChild>
                <Button variant="ghost" size="icon" aria-label="Close details" title="Close (Esc)" className="shrink-0">
                  <X className="h-4 w-4" aria-hidden="true" />
                </Button>
              </SheetClose>
            </div>

            <div className="min-h-0 flex-1 overflow-y-auto overflow-x-hidden p-6">
              <div className="grid min-w-0 grid-cols-1 gap-4 [&>*]:min-w-0">
              {/* Ratification status strip */}
              <div className="flex min-w-0 flex-wrap items-center justify-between gap-2 border-b border-[var(--border)] pb-3">
                <div className="flex flex-wrap items-center gap-2">
                  {slice.last_verdict && slice.last_verdict !== "pending" ? (
                    <VerdictBadge verdict={slice.last_verdict} />
                  ) : (
                    <span className="font-mono text-[12px] text-[var(--muted)]">No runs yet ·</span>
                  )}
                  {(risk === "medium" || risk === "high") && <RiskBadge risk={risk} />}
                  <span className="font-mono text-[12px] text-[var(--muted)]">{formatState(slice.state)}</span>
                </div>
                <span className="font-mono text-[12px] text-[var(--muted)]">
                  attempt {slice.attempt}
                </span>
              </div>

              {/* Stacked non-exclusive alerts (blocked, high risk, expired lease never mask each other) */}
              {(slice.block_reason || isHighRisk || (leaseExpired && !isMerged)) && (
                <div className="grid min-w-0 grid-cols-1 gap-2" aria-label="Slice alerts">
                  {slice.block_reason && (
                    <div
                      role="alert"
                      className="flex min-w-0 items-start gap-2 rounded-[4px] border border-[var(--amber)] bg-[var(--amber-bg)] px-3 py-2 text-[12.5px] font-medium text-[var(--amber)]"
                    >
                      <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                      <span className="min-w-0 break-words">Blocked: {slice.block_reason}</span>
                    </div>
                  )}
                  {isHighRisk && (
                    <div
                      role="alert"
                      className="flex min-w-0 items-start gap-2 rounded-[4px] border border-[var(--red)] bg-[var(--red-bg)] px-3 py-2 text-[12.5px] font-medium text-[var(--red)]"
                    >
                      <ShieldAlert className="mt-0.5 h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                      <span className="min-w-0 break-words">
                        High merge risk — review diff &amp; run check.sh in Git
                      </span>
                    </div>
                  )}
                  {leaseExpired && !isMerged && (
                    <div
                      role="alert"
                      className="flex min-w-0 items-start gap-2 rounded-[4px] border border-[var(--red)] bg-[var(--red-bg)] px-3 py-2 text-[12.5px] font-medium text-[var(--red)]"
                    >
                      <Clock className="mt-0.5 h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                      <span className="min-w-0 break-words">
                        Lease expired{slice.owner ? ` (${slice.owner})` : ""} — take over or renew before continuing
                      </span>
                    </div>
                  )}
                </div>
              )}

              {/* Subtle read-only contextual diagnostic trigger on RED / blocked / high-friction slices */}
              {hasFriction && (
                <div className="space-y-2">
                  <button
                    type="button"
                    aria-expanded={diagOpen}
                    onClick={() => void toggleDiagnosis()}
                    className="inline-flex cursor-pointer items-center gap-1.5 rounded-[4px] border border-[var(--border)] bg-[var(--surface-subtle)] px-2.5 py-1 text-[12px] font-medium text-[var(--ink)] transition-colors hover:border-[var(--border-strong)] hover:text-[var(--accent)]"
                  >
                    <Activity className="h-3.5 w-3.5 shrink-0 text-[var(--accent)]" aria-hidden="true" />
                    <span>{diagOpen ? "Hide stall diagnosis" : "Why did this stall?"}</span>
                  </button>
                  {diagOpen && (
                    <div
                      id="slice-diagnosis-panel"
                      className="space-y-2 rounded-[6px] border border-[var(--border)] bg-[var(--bg)] p-3 text-[12.5px]"
                    >
                      {diagLoading && <p className="m-0 text-[var(--muted)]">Analyzing run-ledger signals…</p>}
                      {diagErr && <p className="m-0 text-[var(--red)]">Diagnosis unavailable: {diagErr}</p>}
                      {diagData && !diagLoading && (
                        <>
                          <p className="m-0 font-medium text-[var(--ink)]">{diagData.summary}</p>
                          {diagData.signals.length > 0 && (
                            <ul className="m-0 list-disc space-y-1 pl-4 text-[var(--muted)]">
                              {diagData.signals.map((sig, i) => (
                                <li key={i}>{sig}</li>
                              ))}
                            </ul>
                          )}
                          <p className="m-0 border-t border-[var(--border)] pt-2 font-mono text-[11.5px] text-[var(--muted)]">
                            Next: <span className="text-[var(--ink)]">{diagData.suggested_action}</span>
                          </p>
                        </>
                      )}
                    </div>
                  )}
                </div>
              )}

              {/* Metadata (icon-led, hide empty rows) */}
              <dl className="m-0 grid min-w-0 grid-cols-[120px_minmax(0,1fr)] gap-x-3 gap-y-2 border-b border-[var(--border)] pb-4 text-[13px]">
                <dt className="inline-flex items-center gap-1.5 text-[var(--muted)]">
                  <FolderGit2 className="h-3.5 w-3.5 shrink-0 opacity-75" aria-hidden="true" />
                  <span>Repository</span>
                </dt>
                <dd className="m-0 min-w-0 break-words font-mono">{slice.repo}</dd>
                {hasBranch && (
                  <>
                    <dt className="inline-flex items-center gap-1.5 text-[var(--muted)]">
                      <GitBranch className="h-3.5 w-3.5 shrink-0 opacity-75" aria-hidden="true" />
                      <span>Branch</span>
                    </dt>
                    <dd className="m-0 flex min-w-0 flex-wrap items-center justify-between gap-2 break-words font-mono">
                      <span className="min-w-0 break-all">{slice.branch}</span>
                      <InlineCopyButton
                        copyText={slice.branch!}
                        ariaLabel={`Copy branch ${slice.branch}`}
                        onAnnounce={onAnnounce}
                      />
                    </dd>
                  </>
                )}
                {slice.intent_lock && (
                  <>
                    <dt className="inline-flex items-center gap-1.5 text-[var(--muted)]">
                      <Lock className="h-3.5 w-3.5 shrink-0 opacity-75" aria-hidden="true" />
                      <span>Intent lock</span>
                    </dt>
                    <dd className="m-0 min-w-0 break-all font-mono">{slice.intent_lock}</dd>
                  </>
                )}
                {(slice.claims?.length ?? 0) > 0 && (
                  <>
                    <dt className="inline-flex items-center gap-1.5 text-[var(--muted)]">
                      <FileCheck2 className="h-3.5 w-3.5 shrink-0 opacity-75" aria-hidden="true" />
                      <span>Claims</span>
                    </dt>
                    <dd className="m-0 min-w-0 break-words font-mono">{(slice.claims ?? []).join(", ")}</dd>
                  </>
                )}
                {(slice.needs?.length ?? 0) > 0 && (
                  <>
                    <dt className="inline-flex items-center gap-1.5 text-[var(--muted)]">
                      <Link2 className="h-3.5 w-3.5 shrink-0 opacity-75" aria-hidden="true" />
                      <span>Needs</span>
                    </dt>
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
                <dt className="inline-flex items-center gap-1.5 text-[var(--muted)]">
                  <Clock className="h-3.5 w-3.5 shrink-0 opacity-75" aria-hidden="true" />
                  <span>Lease</span>
                </dt>
                <dd
                  className={cn(
                    "m-0 min-w-0 break-words font-mono",
                    lease?.level === "expired"
                      ? "font-medium text-[var(--red)]"
                      : lease?.level === "warn"
                        ? "text-[var(--amber)]"
                        : ""
                  )}
                >
                  {lease?.text}
                </dd>
              </dl>

              {/* Unified Git & CLI command bench */}
              <div className="grid min-w-0 grid-cols-1 gap-2" aria-label="Git and CLI commands">
                {hasBranch && (
                  <CommandRow
                    title={isReady ? "Review & run check.sh" : "Checkout branch"}
                    code={checkoutCmd}
                    copyText={checkoutCmd}
                    primary
                    onAnnounce={onAnnounce}
                  />
                )}
                {!isReady && (
                  <CommandRow
                    title="Verify locally"
                    code="./scripts/check.sh"
                    copyText="./scripts/check.sh"
                    onAnnounce={onAnnounce}
                  />
                )}
                {!isMerged && (
                  <CommandRow
                    title={leaseCmdTitle}
                    code={leaseCmd}
                    copyText={leaseCmd}
                    primary={!hasBranch}
                    onAnnounce={onAnnounce}
                  />
                )}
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
                    <Button variant="danger" size="sm" onClick={() => void loadRuns(slice.id, true)}>
                      Retry
                    </Button>
                  </div>
                )}

                {loading ? (
                  <p className="text-[13px] text-[var(--muted)]">Loading runs…</p>
                ) : loadErr ? (
                  <div className="flex items-center gap-2.5">
                    <p role="alert" className="m-0 text-[13px] text-[var(--red)]">
                      Couldn&apos;t load run history ({loadErr}) — check <code className="font-mono">mill serve</code> logs or retry.
                    </p>
                    <Button variant="danger" size="sm" onClick={() => void loadRuns(slice.id, false)}>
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
                          {(r.duration_sec > 0 || r.model || r.amendments > 0 || r.footprint_findings > 0 || r.req_diff_direction) && (
                            <div className="flex min-w-0 flex-wrap gap-x-3 gap-y-1 text-[12px] text-[var(--muted)]">
                              {r.duration_sec > 0 && <span className="font-mono">{formatDuration(r.duration_sec)}</span>}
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
                          )}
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
  ariaLabel,
  onAnnounce,
}: {
  copyText: string;
  ariaLabel: string;
  onAnnounce: (msg: string) => void;
}) {
  const [status, setStatus] = useState<"idle" | "copied" | "error">("idle");
  const timerRef = useRef<number | null>(null);

  useEffect(() => {
    return () => {
      if (timerRef.current !== null) window.clearTimeout(timerRef.current);
    };
  }, []);

  const handleCopy = async () => {
    try {
      if (!navigator.clipboard?.writeText) throw new Error("unavailable");
      await navigator.clipboard.writeText(copyText);
      setStatus("copied");
      onAnnounce(`${ariaLabel}: Copied`);
    } catch {
      setStatus("error");
      onAnnounce(`${ariaLabel}: Copy failed`);
    }
    if (timerRef.current !== null) window.clearTimeout(timerRef.current);
    timerRef.current = window.setTimeout(() => setStatus("idle"), 1600);
  };

  return (
    <Button
      variant="ghost"
      size="icon"
      aria-label={ariaLabel}
      title={status === "copied" ? "Copied" : status === "error" ? "Copy failed" : ariaLabel}
      onClick={handleCopy}
      className="h-8 w-8 shrink-0"
    >
      {status === "copied" ? (
        <Check className="h-3.5 w-3.5 text-[var(--accent)]" aria-hidden="true" />
      ) : status === "error" ? (
        <AlertTriangle className="h-3.5 w-3.5 text-[var(--red)]" aria-hidden="true" />
      ) : (
        <Copy className="h-3.5 w-3.5" aria-hidden="true" />
      )}
    </Button>
  );
}

function CommandRow({
  title,
  code,
  copyText,
  primary = false,
  onAnnounce,
}: {
  title: string;
  code: string;
  copyText: string;
  primary?: boolean;
  onAnnounce: (msg: string) => void;
}) {
  const [copied, setCopied] = useState(false);
  const codeRef = useRef<HTMLElement>(null);
  const timerRef = useRef<number | null>(null);

  useEffect(() => {
    return () => {
      if (timerRef.current !== null) window.clearTimeout(timerRef.current);
    };
  }, []);

  const handleCopy = async () => {
    if (!copyText) return;
    try {
      if (!navigator.clipboard?.writeText) throw new Error("unavailable");
      await navigator.clipboard.writeText(copyText);
      setCopied(true);
      onAnnounce(`${title}: Copied`);
    } catch {
      if (codeRef.current) {
        const range = document.createRange();
        range.selectNodeContents(codeRef.current);
        const sel = window.getSelection();
        sel?.removeAllRanges();
        sel?.addRange(range);
      }
      onAnnounce(`${title}: Clipboard unavailable, command selected`);
    }
    if (timerRef.current !== null) window.clearTimeout(timerRef.current);
    timerRef.current = window.setTimeout(() => setCopied(false), 1400);
  };

  return (
    <div className="flex min-w-0 items-center justify-between gap-3 rounded-[4px] border border-[var(--border)] bg-[var(--bg)] px-3 py-2">
      <div className="flex min-w-0 flex-1 items-center gap-2.5">
        <Terminal className="h-3.5 w-3.5 shrink-0 text-[var(--muted)]" aria-hidden="true" />
        <div className="min-w-0 flex-1">
          <div className="text-[12px] font-medium text-[var(--ink)]">{title}</div>
          <code
            ref={codeRef}
            className="mt-0.5 block break-all whitespace-pre-wrap font-mono text-[11.5px] leading-relaxed text-[var(--muted)]"
          >
            {code}
          </code>
        </div>
      </div>
      <Button
        variant={primary ? "primary" : "ghost"}
        size="sm"
        onClick={handleCopy}
        className="shrink-0"
      >
        {copied ? <Check className="h-3.5 w-3.5" aria-hidden="true" /> : <Copy className="h-3.5 w-3.5" aria-hidden="true" />}
        <span>{copied ? "Copied" : "Copy"}</span>
      </Button>
    </div>
  );
}
