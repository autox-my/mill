import type { RiskLevel, Verdict } from "@/types/mill";
import { cn } from "@/lib/utils";

const VERDICT_STYLES: Record<Verdict, string> = {
  GREEN: "text-[var(--green)] bg-[var(--green-bg)]",
  RED: "text-[var(--red)] bg-[var(--red-bg)]",
  UNDECIDABLE: "text-[var(--amber)] bg-[var(--amber-bg)]",
  pending: "text-[var(--muted)] bg-[var(--surface-subtle)]",
};

const RISK_STYLES: Record<RiskLevel, string> = {
  high: "text-[var(--red)] bg-[var(--red-bg)]",
  medium: "text-[var(--amber)] bg-[var(--amber-bg)]",
  low: "text-[var(--muted)] bg-[var(--surface-subtle)]",
};

export function VerdictBadge({ verdict, className }: { verdict?: Verdict; className?: string }) {
  const val: Verdict = verdict && verdict in VERDICT_STYLES ? verdict : "pending";
  return (
    <span
      className={cn(
        "inline-flex items-center rounded-[4px] px-1.5 py-0.5 font-mono text-[12px] font-semibold leading-tight whitespace-nowrap",
        VERDICT_STYLES[val],
        className
      )}
    >
      {val}
    </span>
  );
}

export function RiskBadge({ risk, className }: { risk?: RiskLevel; className?: string }) {
  const val: RiskLevel = risk && risk in RISK_STYLES ? risk : "low";
  return (
    <span
      className={cn(
        "inline-flex items-center rounded-[4px] px-1.5 py-0.5 font-mono text-[12px] font-semibold leading-tight whitespace-nowrap",
        RISK_STYLES[val],
        className
      )}
    >
      {val} risk
    </span>
  );
}
