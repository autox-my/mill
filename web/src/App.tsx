import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Columns3, Flame, Moon, RefreshCw, ScrollText, Sun, User } from "lucide-react";
import type { ObserverReport, QuickFilter, RunEvent, SessionInfo, Slice, StatsSummary, ViewTab } from "@/types/mill";
import { ApiError, apiFetch, fetchAllDashboardData } from "@/lib/api";
import { Button } from "@/components/ui/button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { HelpPopover } from "@/components/HelpPopover";
import { BoardView } from "@/components/BoardView";
import { LedgerView } from "@/components/LedgerView";
import { HotspotsView } from "@/components/HotspotsView";
import { SliceDrawer } from "@/components/SliceDrawer";
import { cn } from "@/lib/utils";

type AuthPhase = "booting" | "boot_error" | "login" | "ready";
type ThemeMode = "light" | "dark";

const TABS: { id: ViewTab; label: string; icon: typeof Columns3 }[] = [
  { id: "board", label: "Board", icon: Columns3 },
  { id: "ledger", label: "Ledger", icon: ScrollText },
  { id: "hotspots", label: "Hotspots", icon: Flame },
];

function getInitialTheme(): ThemeMode {
  const saved = localStorage.getItem("mill_theme");
  if (saved === "light" || saved === "dark") {
    document.documentElement.setAttribute("data-theme", saved);
    return saved;
  }
  return window.matchMedia?.("(prefers-color-scheme: dark)").matches ? "dark" : "light";
}

function readInitialURL() {
  try {
    const params = new URLSearchParams(window.location.search);
    const v = params.get("view");
    const view: ViewTab = v === "ledger" || v === "hotspots" ? v : "board";
    const f = params.get("filter");
    const quickFilter: QuickFilter =
      f === "ready_for_human" || f === "high_risk" || f === "expired" ? f : "";
    return {
      view,
      repo: params.get("repo") ?? "",
      query: params.get("q") ?? "",
      quickFilter,
      exceptionsOnly: params.get("exceptions") === "1",
      sliceId: params.get("slice") ?? "",
    };
  } catch {
    return {
      view: "board" as ViewTab,
      repo: "",
      query: "",
      quickFilter: "" as QuickFilter,
      exceptionsOnly: false,
      sliceId: "",
    };
  }
}

export function App() {
  const isSnapshot = Boolean(window.__MILL_BOOTSTRAP__);
  const initialURL = useMemo(readInitialURL, []);

  const [theme, setTheme] = useState<ThemeMode>(getInitialTheme);
  const [phase, setPhase] = useState<AuthPhase>(isSnapshot ? "ready" : "booting");
  const [authMethod, setAuthMethod] = useState<string>("");
  const [authUser, setAuthUser] = useState<string>("");
  const [bootErrMsg, setBootErrMsg] = useState("");
  const [loginError, setLoginError] = useState("");
  const [tokenInput, setTokenInput] = useState("");
  const [submittingLogin, setSubmittingLogin] = useState(false);

  const [view, setView] = useState<ViewTab>(initialURL.view);
  const [repoFilter, setRepoFilter] = useState(initialURL.repo);
  const [searchQuery, setSearchQuery] = useState(initialURL.query);
  const [quickFilter, setQuickFilter] = useState<QuickFilter>(initialURL.quickFilter);
  const [exceptionsOnly, setExceptionsOnly] = useState(initialURL.exceptionsOnly);
  const [openSecondary, setOpenSecondary] = useState<Record<string, boolean>>({});
  const [activeSliceId, setActiveSliceId] = useState<string | null>(initialURL.sliceId || null);
  const [helpOpen, setHelpOpen] = useState(false);

  const [stats, setStats] = useState<StatsSummary | null>(window.__MILL_BOOTSTRAP__?.stats ?? null);
  const [slices, setSlices] = useState<Slice[]>(window.__MILL_BOOTSTRAP__?.slices ?? []);
  const [runs, setRuns] = useState<RunEvent[]>(window.__MILL_BOOTSTRAP__?.runs ?? []);
  const [report, setReport] = useState<ObserverReport | null>(window.__MILL_BOOTSTRAP__?.report ?? null);
  const [hasLoadedSlices, setHasLoadedSlices] = useState(isSnapshot);

  const [syncing, setSyncing] = useState(false);
  const [sseState, setSseState] = useState<"connecting" | "live" | "reconnecting">("connecting");
  const [lastSyncedAt, setLastSyncedAt] = useState<string | null>(null);
  const [syncErr, setSyncErr] = useState<string | null>(null);
  const [pollTick, setPollTick] = useState(0);
  const [, setClockTick] = useState(0);
  const [srMsg, setSrMsg] = useState("");

  const searchRef = useRef<HTMLInputElement>(null);
  const syncingRef = useRef(false);
  const activeSliceIdRef = useRef<string | null>(activeSliceId);
  activeSliceIdRef.current = activeSliceId;

  useEffect(() => {
    setOpenSecondary({});
  }, [repoFilter, searchQuery, quickFilter]);

  const announceSR = useCallback((msg: string) => {
    setSrMsg("");
    window.setTimeout(() => setSrMsg(msg), 10);
  }, []);

  const toggleTheme = () => {
    const next: ThemeMode = theme === "dark" ? "light" : "dark";
    document.documentElement.setAttribute("data-theme", next);
    localStorage.setItem("mill_theme", next);
    setTheme(next);
  };

  const refreshAll = useCallback(async (announce = false) => {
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
  }, [isSnapshot, announceSR]);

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
    if (!isSnapshot) {
      void bootSession();
    }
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
      const eventTypes = [
        "slice.created",
        "slice.claimed",
        "slice.renewed",
        "slice.updated",
        "slice.blocked",
        "slice.needs_updated",
        "run.recorded",
      ];
      for (const t of eventTypes) {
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

  // Sync URL query params for team deep-linking
  useEffect(() => {
    if (isSnapshot || phase !== "ready") return;
    try {
      const params = new URLSearchParams();
      if (view !== "board") params.set("view", view);
      if (repoFilter) params.set("repo", repoFilter);
      if (searchQuery.trim()) params.set("q", searchQuery.trim());
      if (quickFilter) params.set("filter", quickFilter);
      if (exceptionsOnly) params.set("exceptions", "1");
      if (activeSliceId) params.set("slice", activeSliceId);
      const qs = params.toString();
      const nextUrl = qs ? `${window.location.pathname}?${qs}` : window.location.pathname;
      history.replaceState(null, "", nextUrl);
    } catch {
      // ignore in sandboxed origins
    }
  }, [isSnapshot, phase, view, repoFilter, searchQuery, quickFilter, exceptionsOnly, activeSliceId]);

  const repos = useMemo(
    () => [...new Set(slices.map((s) => s.repo).filter(Boolean))].sort(),
    [slices]
  );

  const activeSlice = useMemo(
    () => (activeSliceId ? slices.find((s) => s.id === activeSliceId) ?? null : null),
    [slices, activeSliceId]
  );

  const missingSliceId = activeSliceId && hasLoadedSlices && !activeSlice ? activeSliceId : null;

  // Keyboard shortcuts (zero animation on 100+/day keyboard actions per DESIGN.md)
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (phase !== "ready" || activeSlice) return;
      const tag = document.activeElement?.tagName ?? "";
      const inField = tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT";
      if (inField) return;
      if (e.key === "/" && view !== "hotspots") {
        e.preventDefault();
        searchRef.current?.focus();
      } else if (e.key === "1") {
        setView("board");
      } else if (e.key === "2") {
        setView("ledger");
      } else if (e.key === "3") {
        setView("hotspots");
      } else if (e.key === "?") {
        e.preventDefault();
        setHelpOpen((open) => !open);
      } else if (e.key === "r" && !e.metaKey && !e.ctrlKey && !isSnapshot) {
        void refreshAll(true);
      }
    };
    document.addEventListener("keydown", onKeyDown);
    return () => document.removeEventListener("keydown", onKeyDown);
  }, [phase, activeSlice, view, isSnapshot, refreshAll]);

  const handleLoginSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setLoginError("");
    setSubmittingLogin(true);
    try {
      await apiFetch("/auth/login", {
        method: "POST",
        body: JSON.stringify({ token: tokenInput.trim() }),
        skipAuthRedirect: true,
      });
      setTokenInput("");
      setPhase("ready");
      await refreshAll();
    } catch (err) {
      setLoginError(err instanceof Error ? err.message : "Sign in failed");
    } finally {
      setSubmittingLogin(false);
    }
  };

  const handleLogout = async () => {
    try {
      await fetch("/auth/logout", { method: "POST", credentials: "same-origin" });
    } catch {
      // ignore network error on logout
    }
    setActiveSliceId(null);
    setLoginError("");
    setPhase("login");
  };

  const hasClearableFilters = Boolean(
    repoFilter ||
      searchQuery.trim() ||
      (view === "board" && quickFilter) ||
      (view === "ledger" && exceptionsOnly)
  );

  const clearFilters = () => {
    setRepoFilter("");
    setSearchQuery("");
    if (view === "board") setQuickFilter("");
    if (view === "ledger") setExceptionsOnly(false);
  };

  const handleTabKeyDown = (e: React.KeyboardEvent, idx: number) => {
    let nextIdx = -1;
    if (e.key === "ArrowRight") nextIdx = (idx + 1) % TABS.length;
    else if (e.key === "ArrowLeft") nextIdx = (idx - 1 + TABS.length) % TABS.length;
    else if (e.key === "Home") nextIdx = 0;
    else if (e.key === "End") nextIdx = TABS.length - 1;
    if (nextIdx >= 0) {
      e.preventDefault();
      setView(TABS[nextIdx].id);
      document.getElementById(`tab-${TABS[nextIdx].id}`)?.focus();
    }
  };

  return (
    <>
      <span id="sr-announcer" className="sr-only" aria-live="polite">
        {srMsg}
      </span>

      {phase === "booting" && (
        <div role="status" className="grid min-h-dvh place-items-center text-[var(--muted)]">
          Loading mill…
        </div>
      )}

      {phase === "boot_error" && (
        <main className="grid min-h-dvh place-items-center p-6">
          <section className="w-full max-w-[380px] rounded-[var(--radius)] border border-[var(--border)] bg-[var(--surface)] p-7">
            <h1 className="m-0 mb-2 text-[20px] font-bold tracking-[-0.03em]">mill</h1>
            <p className="m-0 mb-4 text-[var(--muted)]">
              Cannot reach the mill server. Check that <code className="font-mono">mill serve</code> is running and try again.
            </p>
            {bootErrMsg && (
              <p role="alert" className="m-0 mb-4 text-[13px] text-[var(--red)]">
                {bootErrMsg}
              </p>
            )}
            <Button variant="primary" onClick={() => void bootSession()}>
              Retry connection
            </Button>
          </section>
        </main>
      )}

      {phase === "login" && (
        <main className="grid min-h-dvh place-items-center p-6">
          <section
            aria-labelledby="login-title"
            className="w-full max-w-[380px] rounded-[var(--radius)] border border-[var(--border)] bg-[var(--surface)] p-7"
          >
            <h1 id="login-title" className="m-0 mb-2 text-[20px] font-bold tracking-[-0.03em]">
              mill
            </h1>
            <p className="m-0 mb-5 text-[var(--muted)]">
              Enter your API token to open the read-only slice board and run ledger.
            </p>
            <form onSubmit={handleLoginSubmit} className="grid gap-3">
              <label htmlFor="token-input" className="font-medium">
                API token
              </label>
              <input
                id="token-input"
                type="password"
                autoComplete="current-password"
                autoFocus
                required
                placeholder="MILL_API_TOKEN"
                value={tokenInput}
                onChange={(e) => setTokenInput(e.target.value)}
                className="rounded-[6px] border border-[var(--border)] bg-[var(--bg)] px-2.5 py-2 text-[var(--ink)]"
              />
              {loginError && (
                <p role="alert" className="m-0 text-[13px] text-[var(--red)]">
                  {loginError}
                </p>
              )}
              <Button type="submit" variant="primary" disabled={submittingLogin}>
                {submittingLogin ? "Signing in…" : "Sign in"}
              </Button>
            </form>
          </section>
        </main>
      )}

      {phase === "ready" && (
        <div className="min-h-dvh bg-[var(--bg)]">
          <a
            href="#main-content"
            className="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-50 focus:rounded-[4px] focus:border focus:border-[var(--border-strong)] focus:bg-[var(--surface)] focus:px-3 focus:py-1.5 text-[13px] font-medium text-[var(--ink)]"
          >
            Skip to main content
          </a>

          {/* Full-bleed 52px hairline top bar */}
          <header className="border-b border-[var(--border)] bg-[var(--bg)]">
            <div className="mx-auto flex h-[52px] max-w-[1440px] items-center justify-between gap-2 px-3 sm:gap-4 sm:px-6">
              <div className="flex h-full min-w-0 items-center gap-2.5 sm:gap-6">
                <span className="m-0 flex shrink-0 items-center gap-2 text-[15px] font-semibold tracking-[-0.02em] text-[var(--ink)]">
                  <svg
                    width="16"
                    height="16"
                    viewBox="0 0 16 16"
                    fill="none"
                    aria-hidden="true"
                    className="shrink-0"
                  >
                    <rect x="1.5" y="7" width="3" height="7.5" rx="0.75" fill="currentColor" opacity="0.45" />
                    <rect x="6.5" y="4.5" width="3" height="10" rx="0.75" fill="currentColor" opacity="0.75" />
                    <rect x="11.5" y="1.5" width="3" height="13" rx="0.75" fill="var(--accent)" />
                  </svg>
                  <span>mill</span>
                </span>

                <nav
                  role="tablist"
                  aria-label="Primary views"
                  className="flex h-full items-stretch gap-0.5 sm:gap-1"
                >
                  {TABS.map((tab, idx) => {
                    const active = view === tab.id;
                    const Icon = tab.icon;
                    return (
                      <button
                        key={tab.id}
                        id={`tab-${tab.id}`}
                        type="button"
                        role="tab"
                        aria-selected={active}
                        aria-controls={`${tab.id}-panel`}
                        tabIndex={active ? 0 : -1}
                        onClick={() => setView(tab.id)}
                        onKeyDown={(e) => handleTabKeyDown(e, idx)}
                        className={cn(
                          "relative flex cursor-pointer items-center gap-1.5 px-2 text-[12.5px] font-medium transition-colors sm:px-2.5 sm:text-[13px]",
                          active
                            ? "text-[var(--ink)] after:absolute after:inset-x-0 after:bottom-0 after:h-[2px] after:bg-[var(--accent)]"
                            : "text-[var(--muted)] hover:text-[var(--ink)]"
                        )}
                      >
                        <Icon className="hidden h-3.5 w-3.5 sm:inline-block" aria-hidden="true" />
                        <span>{tab.label}</span>
                      </button>
                    );
                  })}
                </nav>
              </div>

              <div className="flex shrink-0 items-center gap-1 sm:gap-2">
                {isSnapshot ? (
                  <span className="font-mono text-[12px] text-[var(--muted)]">Static snapshot</span>
                ) : syncErr ? (
                  <>
                    <span
                      role="alert"
                      title={lastSyncedAt ? `${syncErr} · last synced ${lastSyncedAt}` : syncErr}
                      className="max-w-[140px] truncate rounded-[4px] bg-[var(--red-bg)] px-2 py-0.5 text-[12px] font-medium text-[var(--red)] sm:max-w-none"
                    >
                      {syncErr}
                      {lastSyncedAt ? ` · synced ${lastSyncedAt}` : ""}
                    </span>
                    <Button variant="danger" size="sm" onClick={() => void refreshAll(true)}>
                      Retry
                    </Button>
                  </>
                ) : sseState === "live" ? (
                  <span
                    aria-label={syncing ? "Live stream updating" : "Live stream connected"}
                    title={lastSyncedAt ? `Live SSE stream · synced ${lastSyncedAt} · press r to resync` : "Live SSE stream · press r to resync"}
                    className="inline-flex items-center gap-1.5 px-1 font-mono text-[12px] text-[var(--muted)] sm:px-0"
                  >
                    <span className="h-1.5 w-1.5 rounded-full bg-[var(--accent)]" aria-hidden="true" />
                    <span className="hidden sm:inline">{syncing ? "updating" : "live"}</span>
                  </span>
                ) : (
                  <>
                    <span
                      aria-label={sseState === "reconnecting" ? "Reconnecting to live stream" : "Connecting to live stream"}
                      className="inline-flex items-center gap-1.5 font-mono text-[12px] text-[var(--amber)]"
                    >
                      <span className="h-1.5 w-1.5 rounded-full bg-[var(--amber)]" aria-hidden="true" />
                      <span className="hidden sm:inline">{sseState === "reconnecting" ? "reconnecting" : "connecting"}</span>
                    </span>
                    <Button
                      variant="ghost"
                      size="sm"
                      disabled={syncing}
                      title="Refresh now (r)"
                      onClick={() => void refreshAll(true)}
                    >
                      <RefreshCw className={cn("h-3 w-3", syncing && "animate-spin")} />
                      <span className="hidden sm:inline">Retry</span>
                    </Button>
                  </>
                )}

                <span className="hidden h-3.5 w-[1px] bg-[var(--border)] sm:inline-block" aria-hidden="true" />

                <HelpPopover open={helpOpen} onOpenChange={setHelpOpen} />

                <Button
                  variant="ghost"
                  size="icon"
                  aria-label={`Switch to ${theme === "dark" ? "light" : "dark"} theme`}
                  title={`Theme: ${theme === "dark" ? "Dark" : "Light"}`}
                  onClick={toggleTheme}
                >
                  {theme === "dark" ? <Moon className="h-3.5 w-3.5" aria-hidden="true" /> : <Sun className="h-3.5 w-3.5" aria-hidden="true" />}
                </Button>

                {!isSnapshot && authMethod === "tailscale" && authUser && (
                  <span
                    title={`Tailscale: ${authUser}`}
                    className="hidden items-center gap-1.5 font-mono text-[12px] text-[var(--muted)] md:inline-flex"
                  >
                    <User className="h-3.5 w-3.5" aria-hidden="true" />
                    <span>{authUser.split("@")[0]}</span>
                  </span>
                )}

                {!isSnapshot && authMethod !== "tailscale" && (
                  <Button variant="ghost" size="sm" onClick={() => void handleLogout()}>
                    Sign out
                  </Button>
                )}
              </div>
            </div>
          </header>

          {/* Inline filter hairline strip (Ledger only; Board embeds filters in its unified toolbar) */}
          {view === "ledger" && (
            <div className="border-b border-[var(--border)] bg-[var(--bg)]">
              <div
                id="filter-bar"
                role="search"
                aria-label="Filter runs"
                className="mx-auto flex max-w-[1440px] flex-wrap items-center gap-2.5 px-4 py-2 sm:px-6"
              >
                <Select
                  value={repoFilter || "__all__"}
                  onValueChange={(v) => setRepoFilter(v === "__all__" ? "" : v)}
                >
                  <SelectTrigger id="repo-filter" aria-label="Filter by repository" className="h-8 text-[13px]">
                    <SelectValue placeholder="All repositories" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="__all__">All repositories</SelectItem>
                    {repos.map((r) => (
                      <SelectItem key={r} value={r}>
                        {r}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <label className="sr-only" htmlFor="search-input">
                  Search runs
                </label>
                <input
                  ref={searchRef}
                  id="search-input"
                  type="search"
                  value={searchQuery}
                  onChange={(e) => setSearchQuery(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Escape") {
                      e.preventDefault();
                      if (searchQuery) {
                        setSearchQuery("");
                      } else {
                        e.currentTarget.blur();
                      }
                    }
                  }}
                  placeholder="Filter by ID, repo, verdict, expired… ( / )"
                  className="h-8 min-w-[200px] max-w-[380px] flex-1 rounded-[4px] border border-[var(--border)] bg-[var(--bg)] px-2.5 text-[13px] text-[var(--ink)] placeholder:text-[var(--muted)] focus:border-[var(--border-strong)]"
                />
                {hasClearableFilters && (
                  <Button variant="ghost" size="sm" onClick={clearFilters}>
                    Clear
                  </Button>
                )}
              </div>
            </div>
          )}

          <main id="main-content" tabIndex={-1} className="mx-auto max-w-[1440px] px-4 py-5 focus:outline-none sm:px-6">
            {missingSliceId && (
              <div
                role="alert"
                className="mb-4 flex flex-wrap items-center justify-between gap-2 rounded-[4px] border border-[var(--amber)] bg-[var(--amber-bg)] px-3.5 py-2 text-[13px] text-[var(--amber)]"
              >
                <span>
                  Slice <code className="font-mono font-semibold">{missingSliceId}</code> was not found in the current board.
                </span>
                <Button variant="ghost" size="sm" onClick={() => setActiveSliceId(null)}>
                  Dismiss
                </Button>
              </div>
            )}

            {view === "board" && (
              <section id="board-panel" role="tabpanel" aria-labelledby="tab-board">
                <BoardView
                  slices={slices}
                  repoFilter={repoFilter}
                  searchQuery={searchQuery}
                  quickFilter={quickFilter}
                  isSnapshot={isSnapshot}
                  openSecondary={openSecondary}
                  filterControls={
                    <>
                      <Select
                        value={repoFilter || "__all__"}
                        onValueChange={(v) => setRepoFilter(v === "__all__" ? "" : v)}
                      >
                        <SelectTrigger id="repo-filter" aria-label="Filter by repository" className="h-8 text-[13px]">
                          <SelectValue placeholder="All repositories" />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="__all__">All repositories</SelectItem>
                          {repos.map((r) => (
                            <SelectItem key={r} value={r}>
                              {r}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                      <label className="sr-only" htmlFor="search-input">
                        Search slices
                      </label>
                      <input
                        ref={searchRef}
                        id="search-input"
                        type="search"
                        value={searchQuery}
                        onChange={(e) => setSearchQuery(e.target.value)}
                        onKeyDown={(e) => {
                          if (e.key === "Escape") {
                            e.preventDefault();
                            if (searchQuery) {
                              setSearchQuery("");
                            } else {
                              e.currentTarget.blur();
                            }
                          }
                        }}
                        placeholder="Filter… ( / )"
                        className="h-8 min-w-[160px] flex-1 rounded-[4px] border border-[var(--border)] bg-[var(--bg)] px-2.5 text-[13px] text-[var(--ink)] placeholder:text-[var(--muted)] focus:border-[var(--border-strong)] sm:w-[210px] sm:flex-initial"
                      />
                      {hasClearableFilters && (
                        <Button variant="ghost" size="sm" onClick={clearFilters}>
                          Clear
                        </Button>
                      )}
                    </>
                  }
                  onToggleSecondary={(key, open) =>
                    setOpenSecondary((prev) => ({ ...prev, [key]: open }))
                  }
                  onQuickFilterChange={setQuickFilter}
                  onOpenSlice={(sl) => setActiveSliceId(sl.id)}
                  onAnnounce={announceSR}
                />
              </section>
            )}

            {view === "ledger" && (
              <section id="ledger-panel" role="tabpanel" aria-labelledby="tab-ledger">
                <LedgerView
                  runs={runs}
                  slices={slices}
                  repoFilter={repoFilter}
                  searchQuery={searchQuery}
                  exceptionsOnly={exceptionsOnly}
                  onExceptionsOnlyChange={setExceptionsOnly}
                  isSnapshot={isSnapshot}
                  onOpenSlice={(sl) => setActiveSliceId(sl.id)}
                />
              </section>
            )}

            {view === "hotspots" && (
              <section id="hotspots-panel" role="tabpanel" aria-labelledby="tab-hotspots">
                <HotspotsView
                  stats={stats}
                  report={report}
                  slices={slices}
                  onOpenSlice={(sl) => setActiveSliceId(sl.id)}
                  onAnnounce={announceSR}
                />
              </section>
            )}
          </main>

          <SliceDrawer
            slice={activeSlice}
            allSlices={slices}
            allRuns={runs}
            isSnapshot={isSnapshot}
            pollTick={pollTick}
            onOpenSlice={(sl) => setActiveSliceId(sl.id)}
            onClose={() => setActiveSliceId(null)}
            onAnnounce={announceSR}
          />
        </div>
      )}
    </>
  );
}
