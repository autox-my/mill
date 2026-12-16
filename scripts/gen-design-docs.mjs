#!/usr/bin/env node
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const TOKENS_START = "<!-- BEGIN GENERATED:TOKENS -->";
const TOKENS_END = "<!-- END GENERATED:TOKENS -->";
const PROPS_START = "<!-- BEGIN GENERATED:PROPS -->";
const PROPS_END = "<!-- END GENERATED:PROPS -->";

/** Strip single-line and block comments from CSS or TS source. */
function stripComments(src) {
  return src.replace(/\/\*[\s\S]*?\*\//g, "").replace(/(^|[^:\\])\/\/[^\n]*/g, "$1");
}

/** Find the closing brace matching the opening brace at openIdx. */
function findMatchingBrace(src, openIdx) {
  let depth = 0;
  for (let i = openIdx; i < src.length; i += 1) {
    if (src[i] === "{") depth += 1;
    else if (src[i] === "}") {
      depth -= 1;
      if (depth === 0) return i;
    }
  }
  return -1;
}

/** Extract --var: value pairs from a CSS block body. */
function parseCssVars(blockBody) {
  const vars = new Map();
  const re = /(--[a-z0-9-]+)\s*:\s*([^;]+);/gi;
  let match;
  while ((match = re.exec(blockBody)) !== null) {
    vars.set(match[1].trim(), match[2].trim().replace(/\s+/g, " "));
  }
  return vars;
}

/** Extract the body of a CSS selector block matching regex. */
function extractBlockBySelector(css, selectorRe) {
  const match = selectorRe.exec(css);
  if (!match) return null;
  const openIdx = css.indexOf("{", match.index);
  if (openIdx === -1) return null;
  const closeIdx = findMatchingBrace(css, openIdx);
  if (closeIdx === -1) return null;
  return css.slice(openIdx + 1, closeIdx);
}

/** Extract light and dark CSS custom properties from web/src/index.css. */
export function extractTokens(cssSource) {
  const clean = stripComments(cssSource);
  const rootBody = extractBlockBySelector(clean, /(?:^|\n)\s*:root\s*\{/);
  if (!rootBody) {
    throw new Error("Could not find :root block in index.css");
  }
  const darkAttrBody = extractBlockBySelector(clean, /:root\[data-theme="dark"\]\s*\{/);
  if (!darkAttrBody) {
    throw new Error('Could not find :root[data-theme="dark"] block in index.css');
  }
  const mediaBody = extractBlockBySelector(clean, /@media\s*\(\s*prefers-color-scheme\s*:\s*dark\s*\)\s*\{/);
  const mediaDarkBody = mediaBody
    ? extractBlockBySelector(mediaBody, /:root:not\(\[data-theme="light"\]\)\s*\{/)
    : null;

  const light = parseCssVars(rootBody);
  const dark = parseCssVars(darkAttrBody);

  if (mediaDarkBody) {
    const mediaDark = parseCssVars(mediaDarkBody);
    assertMapsEqual(dark, mediaDark, "dark theme (:root[data-theme=\"dark\"] vs @media prefers-color-scheme: dark)");
  }

  return [...light.entries()].map(([name, lightVal]) => ({
    name,
    light: lightVal,
    dark: dark.has(name) ? dark.get(name) : null,
  }));
}

function assertMapsEqual(a, b, label) {
  const allKeys = new Set([...a.keys(), ...b.keys()]);
  for (const key of allKeys) {
    if (a.get(key) !== b.get(key)) {
      throw new Error(`Token mismatch in ${label} for ${key}: "${a.get(key)}" vs "${b.get(key)}"`);
    }
  }
}

/** Extract exported union type aliases from web/src/types/mill.ts. */
export function extractTypeAliases(tsSource) {
  const clean = stripComments(tsSource);
  const aliases = new Map();
  const re = /export\s+type\s+([A-Za-z0-9_]+)\s*=\s*([^;]+);/g;
  let match;
  while ((match = re.exec(clean)) !== null) {
    const normalized = match[2].replace(/\s+/g, " ").replace(/^\|\s*/, "").trim();
    aliases.set(match[1], normalized);
  }
  return aliases;
}

/** Parse cva(...) variant unions and defaultVariants from a component file. */
function extractCvaConfig(clean) {
  const variants = new Map();
  const defaults = new Map();
  const cvaIdx = clean.indexOf("cva(");
  if (cvaIdx === -1) return { variants, defaults };

  const variantsBody = extractBlockBySelector(clean.slice(cvaIdx), /\bvariants\s*:\s*\{/);
  if (variantsBody) {
    let cursor = 0;
    while (cursor < variantsBody.length) {
      const m = /([A-Za-z0-9_]+)\s*:\s*\{/.exec(variantsBody.slice(cursor));
      if (!m) break;
      const openIdx = cursor + m.index + m[0].length - 1;
      const closeIdx = findMatchingBrace(variantsBody, openIdx);
      if (closeIdx === -1) break;
      const groupBody = variantsBody.slice(openIdx + 1, closeIdx);
      const keys = [...groupBody.matchAll(/(?:^|[,{\n])\s*([A-Za-z0-9_]+)\s*:/g)].map((k) => `"${k[1]}"`);
      if (keys.length > 0) variants.set(m[1], keys.join(" | "));
      cursor = closeIdx + 1;
    }
  }

  const defaultsBody = extractBlockBySelector(clean.slice(cvaIdx), /\bdefaultVariants\s*:\s*\{/);
  if (defaultsBody) {
    for (const m of defaultsBody.matchAll(/([A-Za-z0-9_]+)\s*:\s*("[^"]*"|'[^']*'|true|false|\d+)/g)) {
      defaults.set(m[1], m[2].replace(/'/g, '"'));
    }
  }

  return { variants, defaults };
}

/** Parse interface fields (`name?: type;`) into a list of prop descriptors. */
function parsePropFields(body, typeAliases) {
  const fields = [];
  const entries = body
    .split(/[;\n]/)
    .map((s) => s.trim())
    .filter(Boolean);
  for (const entry of entries) {
    const m = /^([A-Za-z0-9_]+)(\??)\s*:\s*(.+?)\s*,?$/.exec(entry);
    if (!m) continue;
    const rawType = m[3].trim();
    const resolved = typeAliases.get(rawType) ?? rawType;
    fields.push({ name: `${m[1]}${m[2]}`, baseName: m[1], type: resolved });
  }
  return fields;
}

/** Parse destructured parameter defaults like `{ align = "end", sideOffset = 6 }`. */
function parseDestructuredDefaults(paramBlock) {
  const defaults = new Map();
  for (const m of paramBlock.matchAll(/([A-Za-z0-9_]+)\s*=\s*("[^"]*"|'[^']*'|true|false|-?\d+(?:\.\d+)?)/g)) {
    defaults.set(m[1], m[2].replace(/'/g, '"'));
  }
  return defaults;
}

/** Extract named interfaces in a file. */
function extractInterfaces(clean) {
  const interfaces = new Map();
  const re = /(?:export\s+)?interface\s+([A-Za-z0-9_]+)([^{]*)\{/g;
  let match;
  while ((match = re.exec(clean)) !== null) {
    const openIdx = clean.indexOf("{", match.index);
    const closeIdx = findMatchingBrace(clean, openIdx);
    if (closeIdx === -1) continue;
    interfaces.set(match[1], {
      extendsClause: match[2].trim(),
      body: clean.slice(openIdx + 1, closeIdx),
    });
  }
  return interfaces;
}

/** Resolve inline fallback defaults inside function body (e.g. `verdict ? verdict : "pending"`). */
function detectBodyFallbackDefault(fnBody, propName) {
  const re = new RegExp(`\\b${propName}\\b[^;\\n]*:\\s*("[^"]*"|'[^']*')`);
  const m = re.exec(fnBody);
  return m ? m[1].replace(/'/g, '"') : null;
}

/** Extract all exported primitives from a single web/src/components/ui/*.tsx file. */
export function extractFilePrimitives(relPath, tsxSource, typeAliases) {
  const clean = stripComments(tsxSource);
  const { variants, defaults: cvaDefaults } = extractCvaConfig(clean);
  const interfaces = extractInterfaces(clean);
  const rows = [];

  // 1. Direct Radix re-exports: export const Foo = BarPrimitive.Baz;
  for (const m of clean.matchAll(/export\s+const\s+([A-Za-z0-9_]+)\s*=\s*([A-Za-z0-9_]+\.[A-Za-z0-9_]+)\s*;/g)) {
    rows.push({
      component: m[1],
      source: relPath,
      prop: `...props`,
      type: `Radix ${m[2]}`,
      defaultValue: "—",
    });
  }

  // 2. Exported function components: export function Name({ ... }: TypeOrInline) { ... }
  const fnRe = /export\s+function\s+([A-Za-z0-9_]+)\s*\(\s*\{([^}]*)\}\s*:\s*(\{[^}]*\}|[A-Za-z0-9_]+)\s*\)\s*\{/g;
  let fnMatch;
  while ((fnMatch = fnRe.exec(clean)) !== null) {
    const [, name, destructured, typeRef] = fnMatch;
    const bodyStart = fnMatch.index + fnMatch[0].length - 1;
    const bodyEnd = findMatchingBrace(clean, bodyStart);
    const fnBody = bodyEnd !== -1 ? clean.slice(bodyStart + 1, bodyEnd) : "";
    const paramDefaults = parseDestructuredDefaults(destructured);
    const propBody = typeRef.startsWith("{")
      ? typeRef.slice(1, -1)
      : interfaces.get(typeRef)?.body ?? "";

    for (const field of parsePropFields(propBody, typeAliases)) {
      const def =
        paramDefaults.get(field.baseName) ??
        detectBodyFallbackDefault(fnBody, field.baseName) ??
        "—";
      rows.push({
        component: name,
        source: relPath,
        prop: field.name,
        type: field.type,
        defaultValue: def,
      });
    }
  }

  // 3. forwardRef components: export const Name = React.forwardRef<Ref, Props>((({ ... }, ref) => ...))
  const fwdRe = /export\s+const\s+([A-Za-z0-9_]+)\s*=\s*React\.forwardRef\s*<([\s\S]*?)>\s*\(\s*\(\s*\{([^}]*)\}/g;
  let fwdMatch;
  while ((fwdMatch = fwdRe.exec(clean)) !== null) {
    const [, name, genericArgs, destructured] = fwdMatch;
    const paramDefaults = parseDestructuredDefaults(destructured);
    const propsType = splitTopLevelComma(genericArgs)[1]?.trim() ?? "unknown";
    const iface = interfaces.get(propsType);

    if (iface) {
      for (const [vName, vUnion] of variants.entries()) {
        rows.push({
          component: name,
          source: relPath,
          prop: `${vName}?`,
          type: vUnion,
          defaultValue: cvaDefaults.get(vName) ?? "—",
        });
      }
      for (const field of parsePropFields(iface.body, typeAliases)) {
        rows.push({
          component: name,
          source: relPath,
          prop: field.name,
          type: field.type,
          defaultValue: paramDefaults.get(field.baseName) ?? "—",
        });
      }
      const htmlExt = /React\.([A-Za-z0-9_]+<[^>]+>)/.exec(iface.extendsClause);
      if (htmlExt) {
        rows.push({
          component: name,
          source: relPath,
          prop: "...props",
          type: htmlExt[1],
          defaultValue: "—",
        });
      }
    } else {
      for (const [pName, pDef] of paramDefaults.entries()) {
        rows.push({
          component: name,
          source: relPath,
          prop: `${pName}?`,
          type: inferLiteralType(pDef),
          defaultValue: pDef,
        });
      }
      const radixMatch = /typeof\s+([A-Za-z0-9_]+\.[A-Za-z0-9_]+)/.exec(propsType);
      rows.push({
        component: name,
        source: relPath,
        prop: "...props",
        type: radixMatch ? `Radix ${radixMatch[1]}Props` : propsType.replace(/\s+/g, " "),
        defaultValue: "—",
      });
    }
  }

  return rows;
}

function splitTopLevelComma(str) {
  const parts = [];
  let depth = 0;
  let start = 0;
  for (let i = 0; i < str.length; i += 1) {
    const ch = str[i];
    if (ch === "<" || ch === "(" || ch === "{" || ch === "[") depth += 1;
    else if (ch === ">" || ch === ")" || ch === "}" || ch === "]") depth -= 1;
    else if (ch === "," && depth === 0) {
      parts.push(str.slice(start, i));
      start = i + 1;
    }
  }
  parts.push(str.slice(start));
  return parts;
}

function inferLiteralType(val) {
  if (val.startsWith('"')) return "string";
  if (val === "true" || val === "false") return "boolean";
  return "number";
}

function escapePipe(str) {
  return String(str).replace(/\|/g, "\\|");
}

export function renderTokensMarkdown(tokens) {
  const lines = [
    TOKENS_START,
    "_Generated from `web/src/index.css` by `node scripts/gen-design-docs.mjs`. Do not edit manually._",
    "",
    "| Token | Light (`:root`) | Dark (`[data-theme=\"dark\"]`) |",
    "|---|---|---|",
  ];
  for (const t of tokens) {
    const darkCell = t.dark ? `\`${escapePipe(t.dark)}\`` : "_(inherited)_";
    lines.push(`| \`${t.name}\` | \`${escapePipe(t.light)}\` | ${darkCell} |`);
  }
  lines.push(TOKENS_END);
  return lines.join("\n");
}

export function renderPropsMarkdown(rows) {
  const lines = [
    PROPS_START,
    "_Generated from `web/src/components/ui/*.tsx` and `web/src/types/mill.ts` by `node scripts/gen-design-docs.mjs`. Do not edit manually._",
    "",
    "| Primitive | Source | Prop | Type / Allowed Values | Default |",
    "|---|---|---|---|---|",
  ];
  for (const r of rows) {
    const defCell = r.defaultValue === "—" ? "—" : `\`${escapePipe(r.defaultValue)}\``;
    lines.push(
      `| \`${r.component}\` | \`${r.source}\` | \`${r.prop}\` | \`${escapePipe(r.type)}\` | ${defCell} |`
    );
  }
  lines.push(PROPS_END);
  return lines.join("\n");
}

function replaceMarkedSection(doc, startMarker, endMarker, replacement) {
  const startIdx = doc.indexOf(startMarker);
  const endIdx = doc.indexOf(endMarker);
  if (startIdx === -1 || endIdx === -1 || endIdx < startIdx) {
    throw new Error(`Missing or malformed markers in DESIGN.md: ${startMarker} ... ${endMarker}`);
  }
  return doc.slice(0, startIdx) + replacement + doc.slice(endIdx + endMarker.length);
}

/** Generate the expected DESIGN.md content from repo files. */
export function syncDesignDoc(repoRoot) {
  const cssPath = path.join(repoRoot, "web/src/index.css");
  const typesPath = path.join(repoRoot, "web/src/types/mill.ts");
  const uiDir = path.join(repoRoot, "web/src/components/ui");
  const designPath = path.join(repoRoot, "DESIGN.md");

  const tokens = extractTokens(fs.readFileSync(cssPath, "utf8"));
  const typeAliases = extractTypeAliases(fs.readFileSync(typesPath, "utf8"));
  const uiFiles = fs
    .readdirSync(uiDir)
    .filter((f) => f.endsWith(".tsx"))
    .sort();

  const propRows = [];
  for (const file of uiFiles) {
    const src = fs.readFileSync(path.join(uiDir, file), "utf8");
    propRows.push(...extractFilePrimitives(`ui/${file}`, src, typeAliases));
  }

  const current = fs.readFileSync(designPath, "utf8");
  let next = replaceMarkedSection(current, TOKENS_START, TOKENS_END, renderTokensMarkdown(tokens));
  next = replaceMarkedSection(next, PROPS_START, PROPS_END, renderPropsMarkdown(propRows));

  const primitiveCount = new Set(propRows.map((r) => r.component)).size;
  return { current, next, tokenCount: tokens.length, primitiveCount, designPath };
}

function main() {
  const checkOnly = process.argv.includes("--check");
  const scriptDir = path.dirname(fileURLToPath(import.meta.url));
  const repoRoot = path.resolve(scriptDir, "..");

  const { current, next, tokenCount, primitiveCount, designPath } = syncDesignDoc(repoRoot);
  if (checkOnly) {
    if (current !== next) {
      console.error("design-docs: DRIFT detected in DESIGN.md (CSS tokens or ui/ primitive props are out of sync).");
      console.error("Run: node scripts/gen-design-docs.mjs");
      process.exit(1);
    }
    console.log(`design-docs: ok (${tokenCount} tokens, ${primitiveCount} primitives)`);
    return;
  }

  fs.writeFileSync(designPath, next, "utf8");
  console.log(`design-docs: updated DESIGN.md (${tokenCount} tokens, ${primitiveCount} primitives)`);
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main();
}
