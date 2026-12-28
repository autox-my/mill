import { useCallback, useEffect, useMemo, useState } from "react";
import type { QuickFilter, Slice, ViewTab } from "@/types/mill";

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

export function useUrlFilters(isSnapshot: boolean, isReady: boolean) {
  const initialURL = useMemo(readInitialURL, []);

  const [view, setView] = useState<ViewTab>(initialURL.view);
  const [repoFilter, setRepoFilter] = useState(initialURL.repo);
  const [searchQuery, setSearchQuery] = useState(initialURL.query);
  const [quickFilter, setQuickFilter] = useState<QuickFilter>(initialURL.quickFilter);
  const [exceptionsOnly, setExceptionsOnly] = useState(initialURL.exceptionsOnly);
  const [openSecondary, setOpenSecondary] = useState<Record<string, boolean>>({});
  const [activeSliceId, setActiveSliceId] = useState<string | null>(initialURL.sliceId || null);
  const [sliceHistory, setSliceHistory] = useState<string[]>([]);

  useEffect(() => {
    setOpenSecondary({});
  }, [repoFilter, searchQuery, quickFilter]);

  useEffect(() => {
    if (isSnapshot || !isReady) return;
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
  }, [isSnapshot, isReady, view, repoFilter, searchQuery, quickFilter, exceptionsOnly, activeSliceId]);

  const openRootSlice = useCallback((sl: Slice) => {
    setSliceHistory([]);
    setActiveSliceId(sl.id);
  }, []);

  const openChildSlice = useCallback(
    (sl: Slice) => {
      if (activeSliceId && activeSliceId !== sl.id) {
        setSliceHistory((prev) => [...prev, activeSliceId]);
      }
      setActiveSliceId(sl.id);
    },
    [activeSliceId]
  );

  const navigateBackSlice = useCallback(() => {
    setSliceHistory((prev) => {
      if (prev.length === 0) return prev;
      const next = prev.slice(0, -1);
      setActiveSliceId(prev[prev.length - 1]);
      return next;
    });
  }, []);

  const closeSlice = useCallback(() => {
    setActiveSliceId(null);
    setSliceHistory([]);
  }, []);

  const hasClearableFilters = Boolean(
    repoFilter ||
      searchQuery.trim() ||
      (view === "board" && quickFilter) ||
      (view === "ledger" && exceptionsOnly)
  );

  const clearFilters = useCallback(() => {
    setRepoFilter("");
    setSearchQuery("");
    if (view === "board") setQuickFilter("");
    if (view === "ledger") setExceptionsOnly(false);
  }, [view]);

  return {
    view,
    setView,
    repoFilter,
    setRepoFilter,
    searchQuery,
    setSearchQuery,
    quickFilter,
    setQuickFilter,
    exceptionsOnly,
    setExceptionsOnly,
    openSecondary,
    setOpenSecondary,
    activeSliceId,
    setActiveSliceId,
    sliceHistory,
    openRootSlice,
    openChildSlice,
    navigateBackSlice,
    closeSlice,
    hasClearableFilters,
    clearFilters,
  };
}
