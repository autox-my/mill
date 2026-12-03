import type { RiskLevel, Slice } from "@/types/mill";

const RISK_ORDER: Record<RiskLevel, number> = {
  high: 3,
  medium: 2,
  low: 1,
};

export function riskRank(r?: RiskLevel): number {
  return RISK_ORDER[r ?? "low"] ?? 1;
}

export function formatState(s: string): string {
  return String(s || "unknown").replaceAll("_", " ");
}

export function plural(n: number, singular: string, pluralWord: string): string {
  return `${n} ${n === 1 ? singular : pluralWord}`;
}

export function formatDuration(sec: number): string {
  const s = Math.round(Number(sec) || 0);
  if (s <= 0) return "—";
  if (s < 60) return `${s}s`;
  if (s < 3600) {
    const m = Math.floor(s / 60);
    const rem = s % 60;
    return rem > 0 ? `${m}m ${rem}s` : `${m}m`;
  }
  if (s < 86400) {
    const h = Math.floor(s / 3600);
    const m = Math.floor((s % 3600) / 60);
    return m > 0 ? `${h}h ${m}m` : `${h}h`;
  }
  const d = Math.floor(s / 86400);
  const h = Math.floor((s % 86400) / 3600);
  return h > 0 ? `${d}d ${h}h` : `${d}d`;
}

export function formatCost(usd: number): string {
  const n = Number(usd) || 0;
  if (n <= 0) return "—";
  return `$${n.toFixed(n < 0.01 ? 4 : 2)}`;
}

export function formatTokens(n?: number): string {
  const val = Number(n) || 0;
  return val.toLocaleString();
}

export function formatRunTime(iso?: string, now = new Date()): { short: string; full: string } {
  if (!iso) return { short: "—", full: "" };
  const ms = Date.parse(iso);
  if (Number.isNaN(ms)) return { short: "—", full: iso };
  const d = new Date(ms);
  const timeStr = d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hour12: false });
  const sameDay =
    d.getFullYear() === now.getFullYear() &&
    d.getMonth() === now.getMonth() &&
    d.getDate() === now.getDate();
  const short = sameDay
    ? timeStr
    : `${d.toLocaleDateString([], { month: "short", day: "numeric" })}, ${timeStr}`;
  return { short, full: d.toLocaleString() };
}

export function isLeaseExpired(sl: Slice, isSnapshot: boolean, nowMs = Date.now()): boolean {
  if (isSnapshot || sl.state === "merged" || !sl.owner || !sl.lease_expires_at) return false;
  return Date.parse(sl.lease_expires_at) <= nowMs;
}

export interface LeaseDisplay {
  text: string;
  level: "ok" | "warn" | "expired";
}

export function formatLease(sl: Slice, isSnapshot: boolean, nowMs = Date.now()): LeaseDisplay {
  if (sl.state === "merged") {
    return { text: sl.owner ? `Merged (${sl.owner})` : "Merged", level: "ok" };
  }
  if (!sl.owner) return { text: "Unclaimed", level: "ok" };
  if (isSnapshot || !sl.lease_expires_at) return { text: sl.owner, level: "ok" };
  const diffMs = Date.parse(sl.lease_expires_at) - nowMs;
  if (diffMs <= 0) {
    const agoMin = Math.floor(Math.abs(diffMs) / 60000);
    const label = agoMin === 0 ? "expired just now" : `expired ${agoMin}m ago`;
    return { text: `${sl.owner} · ${label}`, level: "expired" };
  }
  if (diffMs < 60000) {
    return { text: `${sl.owner} · <1m left`, level: "warn" };
  }
  const leftMin = Math.ceil(diffMs / 60000);
  return { text: `${sl.owner} · ${leftMin}m left`, level: leftMin <= 5 ? "warn" : "ok" };
}

export function urgencyRank(sl: Slice, isSnapshot: boolean, nowMs = Date.now()): number {
  const expired = isLeaseExpired(sl, isSnapshot, nowMs) ? 100 : 0;
  const red = sl.last_verdict === "RED" ? 20 : 0;
  return expired + red + riskRank(sl.risk);
}
