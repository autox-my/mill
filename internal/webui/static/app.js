const state = {
  view: "board",
  slices: [],
  runs: [],
  stats: null,
  report: null,
  activeSlice: null,
  timer: null,
  lastSyncedAt: null,
  syncing: false,
  isSnapshot: false,
  authenticated: false,
  openSecondary: new Set(),
};

const PRIMARY_LANES = [
  { key: "human", title: "Ready for human", states: ["ready_for_human"], highlight: true },
  { key: "progress", title: "In progress", states: ["claimed", "red"] },
  { key: "verify", title: "Verify & review", states: ["green", "in_review"] },
];

const SECONDARY_LANES = [
  { key: "backlog", title: "Backlog", states: ["spec", "locked"] },
  { key: "merged", title: "Merged", states: ["merged"] },
];

const el = (id) => document.getElementById(id);

function node(tag, cls, text) {
  const n = document.createElement(tag);
  if (cls) n.className = cls;
  if (text !== undefined && text !== null) n.textContent = String(text);
  return n;
}

function formatState(s) {
  return String(s || "unknown").replaceAll("_", " ");
}

function effectiveTheme() {
  const attr = document.documentElement.getAttribute("data-theme");
  if (attr === "light" || attr === "dark") return attr;
  return window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
}

function updateThemeButton() {
  const btn = el("theme-btn");
  if (!btn) return;
  const cur = effectiveTheme();
  btn.textContent = cur === "dark" ? "Theme: Dark" : "Theme: Light";
}

function initTheme() {
  const saved = localStorage.getItem("mill_theme");
  if (saved === "light" || saved === "dark") {
    document.documentElement.setAttribute("data-theme", saved);
  }
  updateThemeButton();
  el("theme-btn").addEventListener("click", () => {
    const next = effectiveTheme() === "dark" ? "light" : "dark";
    document.documentElement.setAttribute("data-theme", next);
    localStorage.setItem("mill_theme", next);
    updateThemeButton();
  });
}

async function apiFetch(path, opts = {}) {
  const { skipAuthRedirect, ...fetchOpts } = opts;
  const res = await fetch(path, {
    credentials: "same-origin",
    headers: { "Content-Type": "application/json", ...(fetchOpts.headers || {}) },
    ...fetchOpts,
  });
  if (res.status === 401) {
    if (!skipAuthRedirect) {
      showLogin();
      throw new Error("unauthorized");
    }
    throw new Error("Invalid API token. Verify MILL_API_TOKEN and try again.");
  }
  if (!res.ok) {
    let msg = `HTTP ${res.status}`;
    try {
      const body = await res.json();
      if (body && body.error) msg = body.error;
    } catch (_) {}
    throw new Error(msg);
  }
  return res.json();
}

function hideBootLoading() {
  const loader = el("boot-loading");
  if (loader) loader.hidden = true;
}

function showLogin() {
  hideBootLoading();
  stopPolling();
  state.authenticated = false;
  const drawer = el("slice-drawer");
  if (drawer && drawer.open) drawer.close();
  el("app-view").hidden = true;
  el("login-view").hidden = false;
  el("token-input").focus();
}

function showApp() {
  hideBootLoading();
  state.authenticated = true;
  el("login-view").hidden = true;
  el("app-view").hidden = false;
  startPolling();
}

function formatLease(sl) {
  if (!sl.owner) return { text: "Unclaimed", warn: false };
  if (!sl.lease_expires_at) return { text: sl.owner, warn: false };
  const diffMin = Math.round((Date.parse(sl.lease_expires_at) - Date.now()) / 60000);
  if (diffMin <= 0) return { text: `${sl.owner} · lease expired`, warn: true };
  return { text: `${sl.owner} · ${diffMin}m left`, warn: diffMin <= 5 };
}

const RISK_ORDER = { high: 3, medium: 2, low: 1 };

function riskRank(r) {
  return RISK_ORDER[r || "low"] || 1;
}

function riskBadge(r) {
  const val = r && RISK_ORDER[r] ? r : "low";
  return node("span", `risk-badge risk-${val}`, `${val} risk`);
}

function verdictBadge(v) {
  const val = v || "pending";
  return node("span", `verdict verdict-${val}`, val);
}

function currentFilters() {
  return {
    repo: el("repo-filter").value,
    query: el("search-input").value.trim().toLowerCase(),
  };
}

function matchesFilter(sl, { repo, query }) {
  if (repo && sl.repo !== repo) return false;
  if (!query) return true;
  const hay = [sl.id, sl.title, sl.repo, sl.owner, sl.branch, sl.risk, ...(sl.claims || [])]
    .filter(Boolean)
    .join(" ")
    .toLowerCase();
  return hay.includes(query);
}

function syncRepoOptions() {
  const sel = el("repo-filter");
  const prev = sel.value;
  const repos = [...new Set(state.slices.map((s) => s.repo).filter(Boolean))].sort();
  sel.replaceChildren(node("option", "", "All repositories"));
  sel.firstChild.value = "";
  for (const r of repos) {
    const opt = node("option", "", r);
    opt.value = r;
    sel.appendChild(opt);
  }
  sel.value = repos.includes(prev) ? prev : "";
}

function formatDuration(sec) {
  const s = Math.round(Number(sec) || 0);
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  const rem = s % 60;
  return rem > 0 ? `${m}m ${rem}s` : `${m}m`;
}

function formatCost(usd) {
  const n = Number(usd) || 0;
  return `$${n.toFixed(n > 0 && n < 0.01 ? 4 : 2)}`;
}

function renderKPIs() {
  const s = state.stats || { total_slices: 0, green_runs: 0, red_runs: 0, total_amendments: 0, total_findings: 0, total_cost_usd: 0, cycle_time: {} };
  el("kpi-slices").textContent = String(s.total_slices);
  const judged = s.green_runs + s.red_runs;
  el("kpi-pass-rate").textContent = judged > 0 ? `${Math.round((s.green_runs / judged) * 100)}%` : "—";
  el("kpi-amendments").textContent = String(s.total_amendments);
  el("kpi-findings").textContent = String(s.total_findings);
  const ct = s.cycle_time || {};
  el("kpi-cycle-time").textContent = ct.merged_count > 0 ? formatDuration(ct.avg_sec) : "—";
  el("kpi-spend").textContent = formatCost(s.total_cost_usd);
}

function isLeaseExpired(sl) {
  if (!sl.owner || !sl.lease_expires_at) return false;
  return Date.parse(sl.lease_expires_at) <= Date.now();
}

function renderExceptionBar(visible, filters) {
  const bar = el("exception-bar");
  if (!bar) return;
  const readyCount = visible.filter((s) => s.state === "ready_for_human").length;
  const highRiskCount = visible.filter((s) => (s.risk || "low") === "high" && s.state !== "merged").length;
  const expiredCount = visible.filter((s) => isLeaseExpired(s) && s.state !== "merged").length;
  const activeCount = visible.filter((s) => s.state !== "merged").length;

  const group = node("div", "exc-group");
  const makeItem = (label, count, cls) => {
    const span = node("span", count > 0 && cls ? `exc-item ${cls}` : "exc-item");
    span.append(node("strong", "", String(count)), document.createTextNode(` ${label}`));
    return span;
  };
  group.append(
    makeItem("ready for human", readyCount, "is-accent"),
    makeItem("high risk", highRiskCount, "is-danger"),
    makeItem("expired leases", expiredCount, "is-warn"),
    makeItem("active slices", activeCount, "")
  );

  const scope = node("div", "exc-scope");
  const scopeLabel = filters.repo ? `Repo: ${filters.repo}` : "All repositories";
  scope.appendChild(node("span", "mono", scopeLabel));
  if (filters.repo || filters.query) {
    const clearBtn = node("button", "btn-ghost", "Clear filters");
    clearBtn.type = "button";
    clearBtn.addEventListener("click", () => {
      el("repo-filter").value = "";
      el("search-input").value = "";
      renderActiveView();
    });
    scope.appendChild(clearBtn);
  }
  bar.replaceChildren(group, scope);
}

function renderBoard() {
  const grid = el("board-grid");
  const sec = el("board-secondary");
  const activeEl = document.activeElement;
  const focusedSliceId =
    (grid.contains(activeEl) || (sec && sec.contains(activeEl))) ? activeEl.dataset.sliceId : null;
  const filters = currentFilters();
  const visible = state.slices.filter((sl) => matchesFilter(sl, filters));
  renderExceptionBar(visible, filters);

  const lanes = PRIMARY_LANES.map((laneDef) => {
    const items = visible.filter((sl) => laneDef.states.includes(sl.state));
    if (laneDef.key === "human") {
      items.sort((a, b) => riskRank(b.risk) - riskRank(a.risk));
    }
    const lane = node("section", laneDef.highlight ? "lane lane-human" : "lane");
    const head = node("div", "lane-head");
    head.append(node("h2", "lane-title", laneDef.title), node("span", "lane-count", items.length));
    lane.appendChild(head);
    if (items.length === 0) {
      const emptyMsg = laneDef.key === "human" ? "All clear — nothing waiting" : "No slices";
      lane.appendChild(node("p", "empty-note", emptyMsg));
    } else {
      for (const sl of items) lane.appendChild(buildSliceCard(sl));
    }
    return lane;
  });
  grid.replaceChildren(...lanes);

  if (sec) {
    const secondaryNodes = SECONDARY_LANES.map((laneDef) => {
      const items = visible.filter((sl) => laneDef.states.includes(sl.state));
      const det = node("details", "secondary-lane");
      det.open = state.openSecondary.has(laneDef.key);
      det.addEventListener("toggle", () => {
        if (det.open) state.openSecondary.add(laneDef.key);
        else state.openSecondary.delete(laneDef.key);
      });
      const sum = node("summary");
      sum.append(node("span", "", laneDef.title), node("span", "lane-count", `${items.length} slices`));
      det.appendChild(sum);
      if (items.length === 0) {
        det.appendChild(node("p", "empty-note", "No slices"));
      } else {
        const wrap = node("div", "secondary-grid");
        for (const sl of items) wrap.appendChild(buildSliceCard(sl));
        det.appendChild(wrap);
      }
      return det;
    });
    sec.replaceChildren(...secondaryNodes);
  }

  if (focusedSliceId) {
    const root = el("board-panel");
    const target = root.querySelector(`[data-slice-id="${CSS.escape(focusedSliceId)}"]`);
    if (target) target.focus({ preventScroll: true });
  }
}

function buildSliceCard(sl) {
  const risk = sl.risk || "low";
  const isHighRisk = risk === "high";
  const btn = node("button", isHighRisk ? "slice-card slice-card-high-risk" : "slice-card");
  btn.type = "button";
  btn.setAttribute("data-slice-id", sl.id);
  const top = node("div", "card-top");
  const badges = node("span", "card-badges");
  if (risk === "medium" || risk === "high") {
    badges.append(riskBadge(risk));
  }
  if (sl.last_verdict && sl.last_verdict !== "pending") {
    badges.append(verdictBadge(sl.last_verdict));
  }
  top.append(node("span", "mono", sl.id), badges);

  const title = node("div", "card-title", sl.title);
  const metaText = [sl.repo, ...(sl.claims || [])].filter(Boolean).join(" · ");
  const meta = node("div", "card-meta mono", metaText);

  const lease = formatLease(sl);
  const leaseEl = node("div", lease.warn ? "card-meta card-lease-warn" : "card-meta", `${formatState(sl.state)} · ${lease.text}`);

  btn.append(top, title, meta, leaseEl);
  btn.addEventListener("click", () => openSliceDrawer(sl));
  return btn;
}

function renderLedger() {
  const { query, repo } = currentFilters();
  const sliceMap = new Map(state.slices.map((s) => [s.id, s]));
  const tbody = el("ledger-tbody");
  const focusedRunId = tbody.contains(document.activeElement) ? document.activeElement.dataset.runId : null;
  const rows = [];

  for (const r of state.runs) {
    const sl = sliceMap.get(r.slice_id);
    if (repo && (!sl || sl.repo !== repo)) continue;
    if (query) {
      const hay = [r.slice_id, r.harness, r.model, r.phase, r.verdict, r.notes].join(" ").toLowerCase();
      if (!hay.includes(query)) continue;
    }
    const tr = node("tr");
    const sliceCell = node("td");
    if (sl) {
      const link = node("button", "row-btn", r.slice_id);
      link.type = "button";
      link.dataset.runId = String(r.id);
      link.addEventListener("click", () => openSliceDrawer(sl));
      sliceCell.appendChild(link);
    } else {
      sliceCell.appendChild(node("span", "mono", r.slice_id));
    }

    const vCell = node("td");
    vCell.appendChild(verdictBadge(r.verdict));

    tr.append(
      node("td", "mono", `#${r.id}`),
      sliceCell,
      node("td", "", r.harness),
      node("td", "mono", r.model || "—"),
      node("td", "", r.phase),
      vCell,
      node("td", "num", formatDuration(r.duration_sec)),
      node("td", "num", r.amendments),
      node("td", "num", r.footprint_findings),
      node("td", "mono", r.req_diff_direction || "—"),
      node("td", "", r.notes || "—")
    );
    rows.push(tr);
  }
  if (rows.length === 0) {
    const tr = node("tr");
    const td = node("td", "empty-note", "No matching run events");
    td.colSpan = 11;
    tr.appendChild(td);
    rows.push(tr);
  }
  tbody.replaceChildren(...rows);
  if (focusedRunId) {
    const target = tbody.querySelector(`[data-run-id="${CSS.escape(focusedRunId)}"]`);
    if (target) target.focus({ preventScroll: true });
  }
}

function renderHotspots() {
  const rep = state.report;
  const copyReportBtn = el("copy-report-btn");
  if (copyReportBtn) copyReportBtn.disabled = !rep;
  renderTelemetry(rep);
  const hBody = el("hotspots-tbody");
  const pBody = el("patterns-tbody");
  if (!rep || !rep.hotspots || rep.hotspots.length === 0) {
    el("hotspots-meta").textContent = "No run ledger events recorded yet.";
    const tr1 = node("tr");
    const td1 = node("td", "empty-note", "No hotspot slices");
    td1.colSpan = 6;
    tr1.appendChild(td1);
    hBody.replaceChildren(tr1);

    const tr2 = node("tr");
    const td2 = node("td", "empty-note", "No failure patterns");
    td2.colSpan = 3;
    tr2.appendChild(td2);
    pBody.replaceChildren(tr2);
    return;
  }

  el("hotspots-meta").textContent = `${rep.total_events} events · ${rep.red_events} red · ${rep.slice_ids.length} slices analyzed`;
  const sliceMap = new Map(state.slices.map((s) => [s.id, s]));

  hBody.replaceChildren(
    ...rep.hotspots.map((h) => {
      const tr = node("tr");
      const idCell = node("td");
      const sl = sliceMap.get(h.slice_id);
      if (sl) {
        const btn = node("button", "row-btn", h.slice_id);
        btn.type = "button";
        btn.addEventListener("click", () => openSliceDrawer(sl));
        idCell.appendChild(btn);
      } else {
        idCell.appendChild(node("span", "mono", h.slice_id));
      }
      tr.append(
        idCell,
        node("td", "", h.title || "—"),
        node("td", "num", h.total_runs),
        node("td", "num", h.red_runs),
        node("td", "num", h.amendments),
        node("td", "num", h.footprint_findings)
      );
      return tr;
    })
  );

  const patterns = rep.patterns || [];
  if (patterns.length === 0) {
    const tr = node("tr");
    const td = node("td", "empty-note", "No recurring failure patterns");
    td.colSpan = 3;
    tr.appendChild(td);
    pBody.replaceChildren(tr);
  } else {
    pBody.replaceChildren(
      ...patterns.map((p) => {
        const tr = node("tr");
        const slicesCell = node("td");
        const wrap = node("div", "pattern-slices");
        for (const sid of p.slice_ids || []) {
          const sl = sliceMap.get(sid);
          if (sl) {
            const btn = node("button", "row-btn", sid);
            btn.type = "button";
            btn.addEventListener("click", () => openSliceDrawer(sl));
            wrap.appendChild(btn);
          } else {
            wrap.appendChild(node("span", "mono", sid));
          }
        }
        slicesCell.appendChild(wrap);
        tr.append(
          node("td", "mono", p.key),
          node("td", "num", p.count),
          slicesCell
        );
        return tr;
      })
    );
  }
}

function renderTelemetry(rep) {
  const tbody = el("telemetry-tbody");
  if (!tbody) return;
  const src = rep && ((rep.by_model && rep.by_model.length) || (rep.by_harness && rep.by_harness.length)) ? rep : state.stats;
  const rows = [];
  const pushRows = (scope, list) => {
    for (const item of list || []) {
      const tr = node("tr");
      tr.append(
        node("td", "mono", scope),
        node("td", "mono", item.key),
        node("td", "num", item.runs),
        node("td", "num", `${Math.round((item.green_rate || 0) * 100)}%`),
        node("td", "num", formatDuration(item.avg_duration_s)),
        node("td", "num", item.total_tokens || 0),
        node("td", "num", formatCost(item.total_cost_usd))
      );
      rows.push(tr);
    }
  };
  if (src) {
    pushRows("model", src.by_model);
    pushRows("harness", src.by_harness);
  }
  if (rows.length === 0) {
    const tr = node("tr");
    const td = node("td", "empty-note", "No model/harness telemetry recorded yet");
    td.colSpan = 7;
    tr.appendChild(td);
    rows.push(tr);
  }
  tbody.replaceChildren(...rows);
}

function renderDrawerMeta(sl) {
  el("drawer-id").textContent = sl.id;
  el("drawer-subtitle").textContent = sl.title;

  const brief = el("drawer-brief");
  const risk = sl.risk || "low";
  if (brief) {
    brief.classList.toggle("is-high-risk", risk === "high");
    const badges = node("div", "brief-badges");
    badges.append(verdictBadge(sl.last_verdict), riskBadge(risk), node("span", "mono", formatState(sl.state)));
    const noteText =
      risk === "high"
        ? "High merge risk — review diff and run check.sh in Git before ratifying."
        : sl.state === "ready_for_human"
          ? "Ready for human ratification in Git."
          : formatLease(sl).text;
    brief.replaceChildren(badges, node("span", "brief-note", noteText));
  }

  const meta = el("drawer-meta");
  const lease = formatLease(sl);
  const rows = [
    ["Repository", sl.repo],
    ["State", formatState(sl.state)],
    ["Branch", sl.branch || "—"],
    ["Intent lock", sl.intent_lock || "—"],
    ["Claims", (sl.claims || []).join(", ") || "—"],
    ["Lease", `${lease.text} (attempt ${sl.attempt})`],
  ];
  const nodes = [];
  for (const [k, v] of rows) {
    nodes.push(node("dt", "", k), node("dd", "mono", v));
  }
  meta.replaceChildren(...nodes);

  const checkoutBtn = el("copy-checkout-btn");
  if (checkoutBtn) {
    checkoutBtn.disabled = !sl.branch;
    checkoutBtn.title = sl.branch ? "" : "No branch recorded for this slice";
  }
  const branchBtn = el("copy-branch-btn");
  if (branchBtn) {
    branchBtn.disabled = !sl.branch;
    branchBtn.title = sl.branch ? "" : "No branch recorded for this slice";
  }
}

async function openSliceDrawer(sl) {
  state.activeSlice = sl;
  renderDrawerMeta(sl);

  const timeline = el("drawer-runs");
  timeline.replaceChildren(node("p", "empty-note", "Loading runs…"));
  el("slice-drawer").showModal();

  try {
    const runs = state.isSnapshot
      ? state.runs.filter((r) => r.slice_id === sl.id).slice(0, 50)
      : await apiFetch(`/runs?slice_id=${encodeURIComponent(sl.id)}&limit=50`);
    if (runs.length === 0) {
      timeline.replaceChildren(node("p", "empty-note", "No runs recorded for this slice."));
      return;
    }
    timeline.replaceChildren(
      ...runs.map((r) => {
        const item = node("div", "run-item");
        const top = node("div", "card-top");
        top.append(node("span", "mono", `#${r.id} · ${r.harness} (${r.phase})`), verdictBadge(r.verdict));
        const metrics = node("div", "run-metrics");
        metrics.appendChild(node("span", "mono", formatDuration(r.duration_sec)));
        if (r.model) metrics.appendChild(node("span", "mono", r.model));
        if (r.amendments > 0) metrics.appendChild(node("span", "", `${r.amendments} amendments`));
        if (r.footprint_findings > 0) metrics.appendChild(node("span", "", `${r.footprint_findings} findings`));
        if (r.req_diff_direction) metrics.appendChild(node("span", "mono", `req diff: ${r.req_diff_direction}`));
        item.append(top, metrics);
        if (r.notes) item.appendChild(node("div", "", r.notes));
        return item;
      })
    );
  } catch (err) {
    timeline.replaceChildren(node("p", "form-error", err.message));
  }
}

function renderActiveView() {
  renderKPIs();
  renderBoard();
  renderLedger();
  renderHotspots();
}

function switchView(next) {
  state.view = next;
  for (const btn of document.querySelectorAll(".tab-btn")) {
    const active = btn.dataset.view === next;
    btn.classList.toggle("is-active", active);
    btn.setAttribute("aria-selected", active ? "true" : "false");
    btn.tabIndex = active ? 0 : -1;
  }
  el("board-panel").hidden = next !== "board";
  el("ledger-panel").hidden = next !== "ledger";
  el("hotspots-panel").hidden = next !== "hotspots";
}

function syncOpenDrawer() {
  const drawer = el("slice-drawer");
  if (!drawer || !drawer.open || !state.activeSlice) return;
  const updated = state.slices.find((s) => s.id === state.activeSlice.id);
  if (!updated) return;
  state.activeSlice = updated;
  renderDrawerMeta(updated);
}

async function copyWithFeedback(btn, text, successLabel, defaultLabel) {
  if (!btn) return;
  clearTimeout(btn._copyTimer);
  try {
    if (!navigator.clipboard || typeof navigator.clipboard.writeText !== "function") {
      throw new Error("clipboard unavailable");
    }
    await navigator.clipboard.writeText(text);
    btn.textContent = successLabel;
  } catch (_) {
    btn.textContent = "Copy failed";
  }
  btn._copyTimer = setTimeout(() => {
    btn.textContent = defaultLabel;
  }, 1400);
}

async function refreshAll() {
  if (state.isSnapshot || state.syncing) return;
  state.syncing = true;
  const statusEl = el("sync-status");
  const retryBtn = el("sync-retry-btn");
  statusEl.classList.remove("is-error");
  statusEl.removeAttribute("role");
  if (retryBtn) retryBtn.hidden = true;
  statusEl.textContent = "Syncing…";
  try {
    const [stats, slices, runs, report] = await Promise.all([
      apiFetch("/stats"),
      apiFetch("/slices"),
      apiFetch("/runs?limit=100"),
      apiFetch("/observer/report?limit=100"),
    ]);
    if (!state.authenticated) return;
    state.stats = stats;
    state.slices = slices || [];
    state.runs = runs || [];
    state.report = report;
    state.lastSyncedAt = new Date().toLocaleTimeString();
    syncRepoOptions();
    renderActiveView();
    syncOpenDrawer();
    statusEl.textContent = `Synced ${state.lastSyncedAt}`;
  } catch (err) {
    if (err.message !== "unauthorized") {
      statusEl.classList.add("is-error");
      statusEl.setAttribute("role", "alert");
      const suffix = state.lastSyncedAt ? ` · last synced ${state.lastSyncedAt}` : "";
      statusEl.textContent = `Sync failed (${err.message})${suffix}`;
      if (retryBtn) retryBtn.hidden = false;
    }
  } finally {
    state.syncing = false;
  }
}

function startPolling() {
  stopPolling();
  state.timer = setInterval(() => {
    if (!document.hidden) refreshAll();
  }, 10000);
}

function stopPolling() {
  if (state.timer) {
    clearInterval(state.timer);
    state.timer = null;
  }
}

function bindEvents() {
  el("login-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const errEl = el("login-error");
    const submitBtn = el("login-submit");
    errEl.hidden = true;
    const token = el("token-input").value.trim();
    if (submitBtn) {
      submitBtn.disabled = true;
      submitBtn.textContent = "Signing in…";
    }
    try {
      await apiFetch("/auth/login", { method: "POST", body: JSON.stringify({ token }), skipAuthRedirect: true });
      el("token-input").value = "";
      showApp();
      await refreshAll();
    } catch (err) {
      errEl.textContent = err.message;
      errEl.hidden = false;
    } finally {
      if (submitBtn) {
        submitBtn.disabled = false;
        submitBtn.textContent = "Sign in";
      }
    }
  });

  el("logout-btn").addEventListener("click", async () => {
    try {
      await fetch("/auth/logout", { method: "POST", credentials: "same-origin" });
    } catch (_) {}
    showLogin();
  });

  el("refresh-btn").addEventListener("click", refreshAll);
  const retryBtn = el("sync-retry-btn");
  if (retryBtn) retryBtn.addEventListener("click", refreshAll);
  el("repo-filter").addEventListener("change", renderActiveView);
  el("search-input").addEventListener("input", renderActiveView);

  const tabButtons = [...document.querySelectorAll(".tab-btn")];
  for (const btn of tabButtons) {
    btn.addEventListener("click", () => switchView(btn.dataset.view));
    btn.addEventListener("keydown", (e) => {
      const idx = tabButtons.indexOf(btn);
      let nextIdx = -1;
      if (e.key === "ArrowRight") nextIdx = (idx + 1) % tabButtons.length;
      else if (e.key === "ArrowLeft") nextIdx = (idx - 1 + tabButtons.length) % tabButtons.length;
      else if (e.key === "Home") nextIdx = 0;
      else if (e.key === "End") nextIdx = tabButtons.length - 1;
      if (nextIdx >= 0) {
        e.preventDefault();
        switchView(tabButtons[nextIdx].dataset.view);
        tabButtons[nextIdx].focus();
      }
    });
  }

  const drawer = el("slice-drawer");
  el("drawer-close").addEventListener("click", () => drawer.close());
  drawer.addEventListener("click", (e) => {
    if (e.target === drawer) drawer.close();
  });

  el("copy-checkout-btn").addEventListener("click", async () => {
    if (!state.activeSlice || !state.activeSlice.branch) return;
    await copyWithFeedback(
      el("copy-checkout-btn"),
      `git fetch && git checkout ${state.activeSlice.branch}`,
      "Copied",
      "Copy git checkout"
    );
  });

  el("copy-check-btn").addEventListener("click", async () => {
    await copyWithFeedback(el("copy-check-btn"), "./scripts/check.sh", "Copied", "Copy check.sh");
  });

  el("copy-claim-cmd").addEventListener("click", async () => {
    if (!state.activeSlice) return;
    await copyWithFeedback(
      el("copy-claim-cmd"),
      `mill slice claim --id ${state.activeSlice.id} --owner <owner> --ttl 30m`,
      "Copied",
      "Copy claim CLI"
    );
  });

  el("copy-branch-btn").addEventListener("click", async () => {
    if (!state.activeSlice || !state.activeSlice.branch) return;
    await copyWithFeedback(el("copy-branch-btn"), state.activeSlice.branch, "Copied", "Copy branch");
  });

  el("copy-report-btn").addEventListener("click", async () => {
    if (!state.report) return;
    await copyWithFeedback(el("copy-report-btn"), JSON.stringify(state.report, null, 2), "Copied JSON", "Copy report JSON");
  });

  document.addEventListener("keydown", (e) => {
    const tag = document.activeElement ? document.activeElement.tagName : "";
    const inField = tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT";
    if (e.key === "/" && !el("app-view").hidden && !drawer.open && !inField) {
      e.preventDefault();
      el("search-input").focus();
    }
  });
}

async function boot() {
  initTheme();
  bindEvents();
  if (window.__MILL_BOOTSTRAP__) {
    state.isSnapshot = true;
    const data = window.__MILL_BOOTSTRAP__;
    state.stats = data.stats || null;
    state.slices = data.slices || [];
    state.runs = data.runs || [];
    state.report = data.report || null;
    syncRepoOptions();
    renderActiveView();
    hideBootLoading();
    el("login-view").hidden = true;
    el("app-view").hidden = false;
    el("refresh-btn").hidden = true;
    el("logout-btn").hidden = true;
    const retryBtn = el("sync-retry-btn");
    if (retryBtn) retryBtn.hidden = true;
    const statusEl = el("sync-status");
    statusEl.classList.add("is-snapshot");
    statusEl.textContent = "Static snapshot";
    return;
  }
  try {
    await apiFetch("/auth/session", { skipAuthRedirect: true });
    showApp();
    await refreshAll();
  } catch (_) {
    showLogin();
  }
}

boot();
