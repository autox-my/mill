import { useCallback, useEffect, useRef, useState } from "react";
import type { ObserverReport, RunEvent, SessionInfo, Slice, StatsSummary } from "@/types/mill";
import { ApiError, apiFetch, fetchAllDashboardData } from "@/lib/api";

export type AuthPhase = "booting" | "boot_error" | "login" | "ready";
export type SseState = "connecting" | "live" | "reconnecting";

const SSE_EVENT_TYPES = [
  "slice.created",
  "slice.claimed",
  "slice.renewed",
  "slice.updated",
  "slice.blocked",
  "slice.needs_updated",
  "run.recorded",
];

export function useDashboardSync(
  isSnapshot: boolean,
  activeSliceIdRef: { readonly current: string | null },
  announceSR: (msg: string) => void
) {
  const [phase, setPhase] = useState<AuthPhase>(isSnapshot ? "ready" : "booting");
  const [authMethod, setAuthMethod] = useState("");
  const [authUser, setAuthUser] = useState("");
  const [bootErrMsg, setBootErrMsg] = useState("");
  const [loginError, setLoginError] = useState("");

  const [stats, setStats] = useState<StatsSummary | null>(window.__MILL_BOOTSTRAP__?.stats ?? null);
  const [slices, setSlices] = useState<Slice[]>(window.__MILL_BOOTSTRAP__?.slices ?? []);
  const [runs, setRuns] = useState<RunEvent[]>(window.__MILL_BOOTSTRAP__?.runs ?? []);
  const [report, setReport] = useState<ObserverReport | null>(window.__MILL_BOOTSTRAP__?.report ?? null);
  const [hasLoadedSlices, setHasLoadedSlices] = useState(isSnapshot);

  const [syncing, setSyncing] = useState(false);
  const [sseState, setSseState] = useState<SseState>("connecting");
  const [lastSyncedAt, setLastSyncedAt] = useState<string | null>(null);
  const [syncErr, setSyncErr] = useState<string | null>(null);
  const [pollTick, setPollTick] = useState(0);
  const [, setClockTick] = useState(0);

  const syncingRef = useRef(false);

  const refreshAll = useCallback(
    async (announce = false) => {
      if (isSnapshot || syncingRef.current) return;
      syncingRef.current = true;
      setSyncing(true);
      try {
        const res = await fetchAllDashboardData();
        if (res.unauthorized) {
          const pendingSlice = activeSliceIdRef.current;
          setLoginError(
            pendingSlice
              ? `Session expired. Sign in again to return to ${pendingSlice}.`
              : "Session expired. Sign in again to continue."
          );
          setPhase("login");
          return;
        }
        if (res.stats !== undefined) setStats(res.stats);
        if (res.slices !== undefined) {
          setSlices(res.slices);
          setHasLoadedSlices(true);
        }
        if (res.runs !== undefined) setRuns(res.runs);
        if (res.report !== undefined) setReport(res.report);
        if (res.anyFulfilled) {
          setLastSyncedAt(new Date().toLocaleTimeString());
          setPollTick((n) => n + 1);
        }
        if (res.failedLabels.length > 0) {
          setSyncErr(`Sync issue (${res.failedLabels.join(", ")})`);
          if (announce) announceSR(`Refresh partially failed: ${res.failedLabels.join(", ")}`);
        } else {
          setSyncErr(null);
          if (announce) announceSR("Dashboard refreshed");
        }
      } finally {
        syncingRef.current = false;
        setSyncing(false);
      }
    },
    [isSnapshot, announceSR]
  );

  const bootSession = useCallback(async () => {
    if (isSnapshot) return;
    setPhase("booting");
    setBootErrMsg("");
    try {
      const info = await apiFetch<SessionInfo>("/auth/session", { skipAuthRedirect: true });
      setAuthMethod(info?.auth_method ?? "");
      setAuthUser(info?.user ?? "");
      setPhase("ready");
      await refreshAll();
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        setAuthMethod("");
        setAuthUser("");
        setLoginError("");
        setPhase("login");
      } else {
        setBootErrMsg(err instanceof Error ? err.message : "Network error");
        setPhase("boot_error");
      }
    }
  }, [isSnapshot, refreshAll]);

  useEffect(() => {
    if (!isSnapshot) void bootSession();
  }, [isSnapshot, bootSession]);

  // Live SSE subscription (/events) with 30s fallback safety poll
  useEffect(() => {
    if (isSnapshot || phase !== "ready") return;
    let debounceTimer: number | null = null;
    const triggerRefresh = () => {
      if (document.hidden) return;
      if (debounceTimer !== null) window.clearTimeout(debounceTimer);
      debounceTimer = window.setTimeout(() => void refreshAll(), 200);
    };

    let es: EventSource | null = null;
    if (typeof EventSource !== "undefined") {
      setSseState("connecting");
      es = new EventSource("/events");
      es.onopen = () => setSseState("live");
      es.onerror = () => setSseState("reconnecting");
      for (const t of SSE_EVENT_TYPES) {
        es.addEventListener(t, triggerRefresh);
      }
    }

    const fallbackId = window.setInterval(() => {
      if (!document.hidden) void refreshAll();
    }, 30000);

    return () => {
      if (debounceTimer !== null) window.clearTimeout(debounceTimer);
      es?.close();
      window.clearInterval(fallbackId);
    };
  }, [isSnapshot, phase, refreshAll]);

  // Lightweight 30s local tick so lease countdowns stay truthful even during syncErr
  useEffect(() => {
    if (isSnapshot || phase !== "ready") return;
    const id = window.setInterval(() => {
      if (!document.hidden) setClockTick((n) => n + 1);
    }, 30000);
    return () => window.clearInterval(id);
  }, [isSnapshot, phase]);

  return {
    phase,
    setPhase,
    authMethod,
    authUser,
    bootErrMsg,
    loginError,
    setLoginError,
    stats,
    slices,
    runs,
    report,
    hasLoadedSlices,
    syncing,
    sseState,
    lastSyncedAt,
    syncErr,
    pollTick,
    refreshAll,
    bootSession,
  };
}
