import { HelpCircle } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";

const GLOSSARY = [
  ["Intent lock", "Signed .intent/ criteria file in Git defining allowed footprint."],
  ["Amendments", "Mid-slice plan or intent-lock scope changes recorded during runs."],
  ["Footprint findings", "Files modified outside the locked IntentGate footprint."],
  ["Req diff", "Direction of requirement claim changes (tightening, loosening, breaking)."],
  ["UNDECIDABLE", "Verification could not confirm pass or fail; requires human review."],
] as const;

const SHORTCUTS = [
  ["/", "Focus search filter (Board & Ledger)"],
  ["1 / 2 / 3", "Switch Board / Ledger / Hotspots"],
  ["r", "Refresh data now"],
  ["Esc", "Clear search or close drawer"],
] as const;

export function HelpPopover() {
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button variant="ghost" size="icon" aria-label="Glossary and keyboard shortcuts" title="Help & shortcuts">
          <HelpCircle className="h-4 w-4" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-[340px] space-y-3 text-[13px]">
        <div>
          <h3 className="font-semibold text-[var(--ink)] mb-1.5">Domain terms</h3>
          <dl className="space-y-1.5">
            {GLOSSARY.map(([term, desc]) => (
              <div key={term}>
                <dt className="inline font-mono text-[12px] font-semibold text-[var(--ink)]">{term}: </dt>
                <dd className="inline text-[var(--muted)]">{desc}</dd>
              </div>
            ))}
          </dl>
        </div>
        <div className="border-t border-[var(--border)] pt-2.5">
          <h3 className="font-semibold text-[var(--ink)] mb-1.5">Keyboard shortcuts</h3>
          <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1">
            {SHORTCUTS.map(([key, label]) => (
              <div key={key} className="contents">
                <dt className="font-mono text-[12px] text-[var(--ink)]">{key}</dt>
                <dd className="text-[var(--muted)]">{label}</dd>
              </div>
            ))}
          </dl>
        </div>
      </PopoverContent>
    </Popover>
  );
}
