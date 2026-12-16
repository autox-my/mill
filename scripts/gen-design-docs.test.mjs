import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import {
  extractTokens,
  extractTypeAliases,
  extractFilePrimitives,
  syncDesignDoc,
} from "./gen-design-docs.mjs";

test("extractTokens extracts light, dark, and inherited CSS custom properties", () => {
  const css = `
    :root {
      --bg: #f7f7f5;
      --radius: 4px;
    }
    @media (prefers-color-scheme: dark) {
      :root:not([data-theme="light"]) {
        --bg: #0f0f0f;
      }
    }
    :root[data-theme="dark"] {
      --bg: #0f0f0f;
    }
  `;
  const tokens = extractTokens(css);
  assert.deepEqual(tokens, [
    { name: "--bg", light: "#f7f7f5", dark: "#0f0f0f" },
    { name: "--radius", light: "4px", dark: null },
  ]);
});

test("extractTokens throws when media dark block drifts from data-theme dark block", () => {
  const css = `
    :root { --bg: #fff; }
    @media (prefers-color-scheme: dark) {
      :root:not([data-theme="light"]) { --bg: #000; }
    }
    :root[data-theme="dark"] { --bg: #111; }
  `;
  assert.throws(() => extractTokens(css), /Token mismatch/);
});

test("extractFilePrimitives extracts cva variants, union types, defaults, and Radix re-exports", () => {
  const aliases = extractTypeAliases(`export type Verdict = "pending" | "GREEN" | "RED";`);
  const badgeTsx = `
    export function VerdictBadge({ verdict, className }: { verdict?: Verdict; className?: string }) {
      const val: Verdict = verdict ? verdict : "pending";
      return <span>{val}</span>;
    }
  `;
  const rows = extractFilePrimitives("ui/badge.tsx", badgeTsx, aliases);
  assert.equal(rows.length, 2);
  assert.equal(rows[0].component, "VerdictBadge");
  assert.equal(rows[0].prop, "verdict?");
  assert.equal(rows[0].type, '"pending" | "GREEN" | "RED"');
  assert.equal(rows[0].defaultValue, '"pending"');

  const popoverTsx = `
    export const Popover = PopoverPrimitive.Root;
    export const PopoverContent = React.forwardRef<
      React.ComponentRef<typeof PopoverPrimitive.Content>,
      React.ComponentPropsWithoutRef<typeof PopoverPrimitive.Content>
    >(({ className, align = "end", sideOffset = 6, ...props }, ref) => null);
  `;
  const popRows = extractFilePrimitives("ui/popover.tsx", popoverTsx, aliases);
  assert.ok(popRows.some((r) => r.component === "Popover" && r.type === "Radix PopoverPrimitive.Root"));
  assert.ok(popRows.some((r) => r.component === "PopoverContent" && r.prop === "align?" && r.defaultValue === '"end"'));
  assert.ok(popRows.some((r) => r.component === "PopoverContent" && r.prop === "sideOffset?" && r.defaultValue === "6"));
});

test("syncDesignDoc detects drift when token changes", () => {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "mill-design-docs-"));
  try {
    fs.mkdirSync(path.join(tmp, "web/src/components/ui"), { recursive: true });
    fs.mkdirSync(path.join(tmp, "web/src/types"), { recursive: true });
    fs.writeFileSync(
      path.join(tmp, "web/src/index.css"),
      `:root { --bg: #fff; }\n:root[data-theme="dark"] { --bg: #000; }\n`
    );
    fs.writeFileSync(path.join(tmp, "web/src/types/mill.ts"), `export type RiskLevel = "low" | "high";\n`);
    fs.writeFileSync(
      path.join(tmp, "web/src/components/ui/badge.tsx"),
      `export function RiskBadge({ risk }: { risk?: RiskLevel }) { const v = risk ? risk : "low"; return v; }\n`
    );
    fs.writeFileSync(
      path.join(tmp, "DESIGN.md"),
      `# Design\n<!-- BEGIN GENERATED:TOKENS -->\nstale\n<!-- END GENERATED:TOKENS -->\n<!-- BEGIN GENERATED:PROPS -->\nstale\n<!-- END GENERATED:PROPS -->\n`
    );

    const first = syncDesignDoc(tmp);
    assert.notEqual(first.current, first.next);
    fs.writeFileSync(first.designPath, first.next, "utf8");

    const second = syncDesignDoc(tmp);
    assert.equal(second.current, second.next);
    assert.equal(second.tokenCount, 1);
    assert.equal(second.primitiveCount, 1);
  } finally {
    fs.rmSync(tmp, { recursive: true, force: true });
  }
});
