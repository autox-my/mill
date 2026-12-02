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
  pendingSliceId: null,
  drawerRunsKey: "",
  quickFilter: "",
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

function plural(n, singular, pluralWord) {
  return `${n} ${n === 1 ? singular : pluralWord}`;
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
      showLogin("Session expired. Sign in again to continue.");
      const err = new Error("unauthorized");
      err.status = 401;
      throw err;
    }
    const err = new Error("Invalid API token. Verify MILL_API_TOKEN and try again.");
    err.status = 401;
    throw err;
  }
  if (!res.ok) {
    let msg = `HTTP ${res.status}`;
    try {
      const body = await res.json();
      if (body && body.error) msg = body.error;
    } catch (_) {}
    const err = new Error(msg);
    err.status = res.status;
    throw err;
  }
  return res.json();
}

function hideBootLoading() {
  const loader = el("boot-loading");
  if (loader) loader.hidden = true;
}

function showBootError(msg) {
  hideBootLoading();
  stopPolling();
  el("login-view").hidden = true;
  el("app-view").hidden = true;
  const box = el("boot-error");
  const msgEl = el("boot-error-msg");
  if (msgEl) msgEl.textContent = msg || "Network error";
  if (box) box.hidden = false;
}

function showLogin(reason = "") {
  hideBootLoading();
  stopPolling();
  state.authenticated = false;
  const bootErr = el("boot-error");
  if (bootErr) bootErr.hidden = true;
  const drawer = el("slice-drawer");
  if (drawer && drawer.open) drawer.close();
  const errEl = el("login-error");
  if (errEl) {
    errEl.textContent = reason;
    errEl.hidden = !reason;
  }
  el("app-view").hidden = true;
  el("login-view").hidden = false;
  el("token-input").focus();
}

function showApp() {
  hideBootLoading();
  state.authenticated = true;
  const bootErr = el("boot-error");
  if (bootErr) bootErr.hidden = true;
  el("login-view").hidden = true;
  el("app-view").hidden = false;
  startPolling();
}

function formatLease(sl) {
  if (!sl.owner) return { text: "Unclaimed", level: "ok" };
  if (state.isSnapshot || !sl.lease_expires_at) return { text: sl.owner, level: "ok" };
  const diffMin = Math.round((Date.parse(sl.lease_expires_at) - Date.now()) / 60000);
  if (diffMin <= 0) {
    const ago = Math.abs(diffMin);
    const label = ago === 0 ? "expired just now" : `expired ${ago}m ago`;
    return { text: `${sl.owner} · ${label}`, level: "expired" };
  }
  return { text: `${sl.owner} · ${diffMin}m left`, level: diffMin <= 5 ? "warn" : "ok" };
}

function urgencyRank(sl) {
  const expired = isLeaseExpired(sl) ? 100 : 0;
  const red = sl.last_verdict === "RED" ? 20 : 0;
  return expired + red + riskRank(sl.risk);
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
    quickFilter: state.quickFilter,
  };
}

function matchesQuickFilter(sl, quickFilter) {
  if (!quickFilter) return true;
  if (quickFilter === "ready_for_human") return sl.state === "ready_for_human";
  if (quickFilter === "high_risk") return (sl.risk || "low") === "high" && sl.state !== "merged";
  if (quickFilter === "expired") return isLeaseExpired(sl) && sl.state !== "merged";
  return true;
}

function matchesFilter(sl, { repo, query, quickFilter }) {
  if (repo && sl.repo !== repo) return false;
  if (!matchesQuickFilter(sl, quickFilter)) return false;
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
    isLeaseExpired(sl) ? "expired" : "",
    ...(sl.claims || []),
  ]
    .filter(Boolean)
    .join(" ")
    .toLowerCase();
  return hay.includes(query);
}

function syncRepoOptions() {
  const sel = el("repo-filter");
  const prev = state.pendingRepo || sel.value;
  state.pendingRepo = null;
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
  if (state.isSnapshot || !sl.owner || !sl.lease_expires_at) return false;
  return Date.parse(sl.lease_expires_at) <= Date.now();
}

function syncFilterControls() {
  const isHotspots = state.view === "hotspots";
  const filterBar = el("filter-bar");
  const repoSel = el("repo-filter");
  const searchEl = el("search-input");
  const clearBtn = el("clear-filters-btn");
  if (filterBar) filterBar.hidden = isHotspots;
  if (clearBtn) {
    const activeQuick = state.view === "board" ? state.quickFilter : "";
    const hasFilter = Boolean(
      (repoSel && repoSel.value) || (searchEl && searchEl.value.trim()) || activeQuick
    );
    clearBtn.hidden = isHotspots || !hasFilter;
  }
}

function syncURLState() {
  if (state.isSnapshot) return;
  try {
    const params = new URLSearchParams();
    if (state.view && state.view !== "board") params.set("view", state.view);
    const repo = el("repo-filter") ? el("repo-filter").value : "";
    const q = el("search-input") ? el("search-input").value.trim() : "";
    if (repo) params.set("repo", repo);
    if (q) params.set("q", q);
    if (state.quickFilter) params.set("filter", state.quickFilter);
    const drawer = el("slice-drawer");
    if (drawer && drawer.open && state.activeSlice) params.set("slice", state.activeSlice.id);
    const qs = params.toString();
    const nextUrl = qs ? `${window.location.pathname}?${qs}` : window.location.pathname;
    history.replaceState(null, "", nextUrl);
  } catch (_) {}
}

function readURLState() {
  try {
    const params = new URLSearchParams(window.location.search);
    const view = params.get("view");
    if (view === "board" || view === "ledger" || view === "hotspots") {
      switchView(view, { skipURLSync: true });
    }
    const repo = params.get("repo");
    if (repo && el("repo-filter")) {
      state.pendingRepo = repo;
    }
    const q = params.get("q");
    if (q !== null && el("search-input")) {
      el("search-input").value = q;
    }
    const qf = params.get("filter");
    if (qf === "ready_for_human" || qf === "high_risk" || qf === "expired") {
      state.quickFilter = qf;
    }
    state.pendingSliceId = params.get("slice") || null;
  } catch (_) {}
}

function renderExceptionBar(baseVisible, filters) {
  const bar = el("exception-bar");
  if (!bar) return;
  const readyCount = baseVisible.filter((s) => s.state === "ready_for_human").length;
  const highRiskCount = baseVisible.filter((s) => (s.risk || "low") === "high" && s.state !== "merged").length;
  const expiredCount = baseVisible.filter((s) => isLeaseExpired(s) && s.state !== "merged").length;
  const activeCount = baseVisible.filter((s) => s.state !== "merged").length;

  const group = node("div", "exc-group");
  const makeToggle = (label, count, cls, filterKey) => {
    const btn = node("button", count > 0 && cls ? `exc-item ${cls}` : "exc-item");
    btn.type = "button";
    const pressed = filterKey ? state.quickFilter === filterKey : state.quickFilter === "";
    btn.setAttribute("aria-pressed", pressed ? "true" : "false");
    btn.append(node("strong", "", String(count)), document.createTextNode(` ${label}`));
    btn.addEventListener("click", () => {
      state.quickFilter = filterKey && state.quickFilter !== filterKey ? filterKey : "";
      renderActiveView();
      syncURLState();
    });
    return btn;
  };
  group.append(
    makeToggle("ready for human", readyCount, "is-accent", "ready_for_human"),
    makeToggle("high risk", highRiskCount, "is-danger", "high_risk"),
    makeToggle(expiredCount === 1 ? "expired lease" : "expired leases", expiredCount, "is-warn", "expired"),
    makeToggle(activeCount === 1 ? "active slice" : "active slices", activeCount, "", "")
  );

  if (filters.repo) {
    const scope = node("div", "exc-scope");
    scope.appendChild(node("span", "mono", `Repo: ${filters.repo}`));
    bar.replaceChildren(group, scope);
  } else {
    bar.replaceChildren(group);
  }
}

function renderBoard() {
  const grid = el("board-grid");
  const sec = el("board-secondary");
  const activeEl = document.activeElement;
  const focusedSliceId =
    (grid.contains(activeEl) || (sec && sec.contains(activeEl))) ? activeEl.dataset.sliceId : null;
  const filters = currentFilters();
  const baseVisible = state.slices.filter((sl) => matchesFilter(sl, { repo: filters.repo, query: filters.query, quickFilter: "" }));
  const visible = baseVisible.filter((sl) => matchesQuickFilter(sl, filters.quickFilter));
  const hasFilters = Boolean(filters.repo || filters.query || filters.quickFilter);
  renderExceptionBar(baseVisible, filters);

  const lanes = PRIMARY_LANES.map((laneDef) => {
    const allInLane = state.slices.filter((sl) => laneDef.states.includes(sl.state));
    const items = visible.filter((sl) => laneDef.states.includes(sl.state));
    if (laneDef.key === "human") {
      items.sort((a, b) => riskRank(b.risk) - riskRank(a.risk));
    } else {
      items.sort((a, b) => urgencyRank(b) - urgencyRank(a));
    }
    const lane = node("section", laneDef.highlight ? "lane lane-human" : "lane");
    const head = node("div", "lane-head");
    head.append(node("h2", "lane-title", laneDef.title), node("span", "lane-count", items.length));
    lane.appendChild(head);
    if (items.length === 0) {
      let emptyMsg = laneDef.key === "human" ? "All clear — nothing waiting" : "No slices";
      if (hasFilters && allInLane.length > 0) {
        emptyMsg = `No matching slices (${allInLane.length} hidden by filters)`;
      }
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
      const left = node("span", "secondary-summary-left");
      const chev = node("span", "lane-chevron");
      chev.setAttribute("aria-hidden", "true");
      left.append(chev, node("span", "", laneDef.title));
      sum.append(left, node("span", "lane-count", plural(items.length, "slice", "slices")));
      det.appendChild(sum);
      if (items.length === 0) {
        det.appendChild(node("p", "empty-note", hasFilters ? "No matching slices" : "No slices"));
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
  const leaseCls =
    lease.level === "expired"
      ? "card-meta card-lease-expired"
      : lease.level === "warn"
        ? "card-meta card-lease-warn"
        : "card-meta";
  const leaseEl = node("div", leaseCls, `${formatState(sl.state)} · ${lease.text}`);
  btn.setAttribute(
    "aria-label",
    `${sl.id}: ${sl.title}. ${risk} risk, verdict ${sl.last_verdict || "pending"}, ${formatState(sl.state)}, ${lease.text}`
  );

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
      const hay = [
        `#${r.id}`,
        String(r.id),
        r.slice_id,
        sl ? sl.repo : "",
        sl ? sl.title : "",
        sl && isLeaseExpired(sl) ? "expired" : "",
        r.harness,
        r.model,
        r.phase,
        r.verdict,
        r.notes,
      ]
        .filter(Boolean)
        .join(" ")
        .toLowerCase();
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

  const checkoutCode = el("cmd-checkout-code");
  if (checkoutCode) {
    checkoutCode.textContent = sl.branch ? `git fetch && git checkout ${sl.branch}` : "No branch recorded for this slice";
  }
  const claimCode = el("cmd-claim-code");
  if (claimCode) {
    claimCode.textContent = `mill slice claim --id ${sl.id} --owner "$USER" --ttl 30m`;
  }

  const checkoutBtn = el("copy-checkout-btn");
  if (checkoutBtn) {
    checkoutBtn.disabled = !sl.branch;
    checkoutBtn.title = sl.branch ? "" : "No branch recorded for this slice";
  }
  const claimBtn = el("copy-claim-cmd");
  if (claimBtn) {
    const isMerged = sl.state === "merged";
    claimBtn.disabled = isMerged;
    claimBtn.title = isMerged ? "Slice is already merged" : "";
  }
  const branchBtn = el("copy-branch-btn");
  if (branchBtn) {
    branchBtn.disabled = !sl.branch;
    branchBtn.title = sl.branch ? "" : "No branch recorded for this slice";
  }
}

function renderDrawerRuns(runs) {
  const timeline = el("drawer-runs");
  const key = runs.map((r) => `${r.id}:${r.verdict}:${r.duration_sec}`).join("|");
  if (key === state.drawerRunsKey && timeline.childElementCount > 0) return;
  state.drawerRunsKey = key;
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
      if (r.amendments > 0) metrics.appendChild(node("span", "", plural(r.amendments, "amendment", "amendments")));
      if (r.footprint_findings > 0) metrics.appendChild(node("span", "", plural(r.footprint_findings, "finding", "findings")));
      if (r.req_diff_direction) metrics.appendChild(node("span", "mono", `req diff: ${r.req_diff_direction}`));
      item.append(top, metrics);
      if (r.notes) item.appendChild(node("div", "", r.notes));
      return item;
    })
  );
}

async function openSliceDrawer(sl, opts = {}) {
  state.activeSlice = sl;
  state.drawerRunsKey = "";
  renderDrawerMeta(sl);

  const timeline = el("drawer-runs");
  timeline.replaceChildren(node("p", "empty-note", "Loading runs…"));
  const drawer = el("slice-drawer");
  if (!drawer.open) drawer.showModal();
  if (!opts.skipURLSync) syncURLState();

  try {
    const runs = state.isSnapshot
      ? state.runs.filter((r) => r.slice_id === sl.id).slice(0, 50)
      : await apiFetch(`/runs?slice_id=${encodeURIComponent(sl.id)}&limit=50`);
    if (state.activeSlice && state.activeSlice.id === sl.id) {
      renderDrawerRuns(runs);
    }
  } catch (err) {
    const wrap = node("div", "drawer-actions");
    wrap.appendChild(node("p", "form-error", `Failed to load runs: ${err.message}`));
    const retry = node("button", "btn-ghost btn-sm", "Retry");
    retry.type = "button";
    retry.addEventListener("click", () => openSliceDrawer(sl, { skipURLSync: true }));
    wrap.appendChild(retry);
    timeline.replaceChildren(wrap);
  }
}

function renderActiveView() {
  syncFilterControls();
  renderKPIs();
  renderBoard();
  renderLedger();
  renderHotspots();
}

function switchView(next, opts = {}) {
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
  syncFilterControls();
  if (!opts.skipURLSync) syncURLState();
}

async function syncOpenDrawer() {
  const drawer = el("slice-drawer");
  if (!drawer || !drawer.open || !state.activeSlice) return;
  const updated = state.slices.find((s) => s.id === state.activeSlice.id);
  if (!updated) return;
  state.activeSlice = updated;
  renderDrawerMeta(updated);
  if (state.isSnapshot) return;
  try {
    const runs = await apiFetch(`/runs?slice_id=${encodeURIComponent(updated.id)}&limit=50`);
    if (drawer.open && state.activeSlice && state.activeSlice.id === updated.id) {
      renderDrawerRuns(runs);
    }
  } catch (_) {}
}

function announceSR(msg) {
  const sr = el("sr-announcer");
  if (!sr) return;
  sr.textContent = "";
  setTimeout(() => {
    sr.textContent = msg;
  }, 10);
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
    announceSR(`${defaultLabel}: ${successLabel}`);
  } catch (_) {
    btn.textContent = "Copy failed";
    announceSR(`${defaultLabel}: Copy failed`);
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
    const labels = ["stats", "slices", "runs", "observer"];
    const results = await Promise.allSettled([
      apiFetch("/stats"),
      apiFetch("/slices"),
      apiFetch("/runs?limit=100"),
      apiFetch("/observer/report?limit=100"),
    ]);
    if (!state.authenticated) return;

    const failed = [];
    if (results[0].status === "fulfilled") state.stats = results[0].value;
    else if (results[0].reason?.message !== "unauthorized") failed.push(labels[0]);
    if (results[1].status === "fulfilled") state.slices = results[1].value || [];
    else if (results[1].reason?.message !== "unauthorized") failed.push(labels[1]);
    if (results[2].status === "fulfilled") state.runs = results[2].value || [];
    else if (results[2].reason?.message !== "unauthorized") failed.push(labels[2]);
    if (results[3].status === "fulfilled") state.report = results[3].value;
    else if (results[3].reason?.message !== "unauthorized") failed.push(labels[3]);

    const anyFulfilled = results.some((r) => r.status === "fulfilled");
    if (anyFulfilled) {
      state.lastSyncedAt = new Date().toLocaleTimeString();
      syncRepoOptions();
      renderActiveView();
      if (state.pendingSliceId) {
        const target = state.slices.find((s) => s.id === state.pendingSliceId);
        state.pendingSliceId = null;
        if (target) openSliceDrawer(target, { skipURLSync: true });
      } else {
        await syncOpenDrawer();
      }
    }

    if (failed.length > 0) {
      statusEl.classList.add("is-error");
      statusEl.setAttribute("role", "alert");
      const suffix = state.lastSyncedAt ? ` · last synced ${state.lastSyncedAt}` : "";
      statusEl.textContent = `Sync issue (${failed.join(", ")})${suffix}`;
      if (retryBtn) retryBtn.hidden = false;
    } else if (anyFulfilled) {
      statusEl.textContent = `Synced ${state.lastSyncedAt}`;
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
  const bootRetryBtn = el("boot-retry-btn");
  if (bootRetryBtn) bootRetryBtn.addEventListener("click", bootSession);

  el("repo-filter").addEventListener("change", () => {
    renderActiveView();
    syncURLState();
  });
  el("search-input").addEventListener("input", () => {
    renderActiveView();
    syncURLState();
  });
  el("search-input").addEventListener("keydown", (e) => {
    if (e.key === "Escape" && el("search-input").value) {
      e.preventDefault();
      el("search-input").value = "";
      renderActiveView();
      syncURLState();
    }
  });
  const clearBtn = el("clear-filters-btn");
  if (clearBtn) {
    clearBtn.addEventListener("click", () => {
      el("repo-filter").value = "";
      el("search-input").value = "";
      state.quickFilter = "";
      renderActiveView();
      syncURLState();
    });
  }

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
  drawer.addEventListener("close", () => {
    state.activeSlice = null;
    state.drawerRunsKey = "";
    syncURLState();
  });

  el("copy-checkout-btn").addEventListener("click", async () => {
    if (!state.activeSlice || !state.activeSlice.branch) return;
    await copyWithFeedback(
      el("copy-checkout-btn"),
      `git fetch && git checkout ${state.activeSlice.branch}`,
      "Copied",
      "Copy checkout"
    );
  });

  el("copy-check-btn").addEventListener("click", async () => {
    await copyWithFeedback(el("copy-check-btn"), "./scripts/check.sh", "Copied", "Copy check.sh");
  });

  el("copy-claim-cmd").addEventListener("click", async () => {
    if (!state.activeSlice) return;
    await copyWithFeedback(
      el("copy-claim-cmd"),
      `mill slice claim --id ${state.activeSlice.id} --owner "$USER" --ttl 30m`,
      "Copied",
      "Copy claim"
    );
  });

  el("copy-branch-btn").addEventListener("click", async () => {
    if (!state.activeSlice || !state.activeSlice.branch) return;
    await copyWithFeedback(el("copy-branch-btn"), state.activeSlice.branch, "Copied", "Copy branch name");
  });

  el("copy-report-btn").addEventListener("click", async () => {
    if (!state.report) return;
    await copyWithFeedback(el("copy-report-btn"), JSON.stringify(state.report, null, 2), "Copied JSON", "Copy report JSON");
  });

  document.addEventListener("keydown", (e) => {
    const tag = document.activeElement ? document.activeElement.tagName : "";
    const inField = tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT";
    if (e.key === "/" && !el("app-view").hidden && state.view !== "hotspots" && !drawer.open && !inField) {
      e.preventDefault();
      el("search-input").focus();
    }
  });
}

async function bootSession() {
  const loader = el("boot-loading");
  const bootErr = el("boot-error");
  if (bootErr) bootErr.hidden = true;
  if (loader) loader.hidden = false;
  try {
    await apiFetch("/auth/session", { skipAuthRedirect: true });
    showApp();
    await refreshAll();
  } catch (err) {
    if (err && err.status === 401) {
      showLogin();
    } else {
      showBootError(err ? err.message : "Network error");
    }
  }
}

async function boot() {
  initTheme();
  bindEvents();
  readURLState();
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
  await bootSession();
}

boot();
