#!/usr/bin/env node
import fs from "node:fs";
import path from "node:path";
import zlib from "node:zlib";
import { execFileSync } from "node:child_process";
import { fileURLToPath } from "node:url";

const KB = 1024;
const MB = 1024 * 1024;

/** Format a non-negative byte count as B, KB, or MB. */
export function formatBytes(bytes) {
  const abs = Math.abs(bytes);
  if (abs < KB) return `${abs} B`;
  if (abs < MB) return `${(abs / KB).toFixed(1)} KB`;
  return `${(abs / MB).toFixed(1)} MB`;
}

/** Format a signed byte delta with leading + or -. */
export function formatDelta(deltaBytes) {
  const sign = deltaBytes < 0 ? "-" : "+";
  return `${sign}${formatBytes(deltaBytes)}`;
}

/** Measure raw and deterministic level-9 gzipped size of a Buffer. */
export function measureBuffer(buf) {
  return {
    raw: buf.length,
    gzip: zlib.gzipSync(buf, { level: 9 }).length,
  };
}

/** Measure a file on disk, returning null when missing. */
export function measureFile(filePath, { gzip = false } = {}) {
  if (!filePath || !fs.existsSync(filePath)) return null;
  const buf = fs.readFileSync(filePath);
  if (gzip) return measureBuffer(buf);
  return { raw: buf.length };
}

/** Read a file from a git revision as a Buffer, returning null on error. */
export function readGitBlob(ref, relPath, cwd) {
  if (!ref || !relPath) return null;
  const normalized = relPath.split(path.sep).join("/");
  try {
    return execFileSync("git", ["show", `${ref}:${normalized}`], {
      cwd,
      stdio: ["ignore", "pipe", "ignore"],
      maxBuffer: 64 * MB,
    });
  } catch {
    return null;
  }
}

function formatBinarySegment(binary, baseBinary) {
  if (!binary) return "Go binary `N/A`";
  const size = `\`${formatBytes(binary.raw)}\``;
  if (!baseBinary) return `Go binary ${size}`;
  return `Go binary ${size} (\`${formatDelta(binary.raw - baseBinary.raw)}\`)`;
}

function formatAssetSegment(label, asset, baseAsset) {
  if (!asset) return `${label} \`N/A\``;
  const raw = `\`${formatBytes(asset.raw)}\``;
  const gz = `\`${formatBytes(asset.gzip)}\` gzip`;
  if (!baseAsset) return `${label} ${raw} (${gz})`;
  const delta = `\`${formatDelta(asset.gzip - baseAsset.gzip)}\` gzip`;
  return `${label} ${raw} (${gz}, ${delta})`;
}

/** Format the single-line Markdown summary for verification-report. */
export function formatSizeLine({ binary, baseBinary, js, baseJs, css, baseCss }) {
  const parts = [
    formatBinarySegment(binary, baseBinary),
    formatAssetSegment("JS", js, baseJs),
    formatAssetSegment("CSS", css, baseCss),
  ];
  return `- **Sizes:** ${parts.join(" · ")}`;
}

/** Measure head and optional base artifacts and return the Markdown size line. */
export function buildSizeLine({
  cwd = process.cwd(),
  binaryPath = "build/mill",
  baseBinaryPath = "",
  baseRef = "",
  jsPath = "internal/webui/dist/assets/app.js",
  cssPath = "internal/webui/dist/assets/app.css",
} = {}) {
  const resolvePath = (p) => (p ? path.resolve(cwd, p) : "");
  const binary = measureFile(resolvePath(binaryPath));
  const baseBinary = measureFile(resolvePath(baseBinaryPath));
  const js = measureFile(resolvePath(jsPath), { gzip: true });
  const css = measureFile(resolvePath(cssPath), { gzip: true });

  const baseJsBuf = readGitBlob(baseRef, jsPath, cwd);
  const baseCssBuf = readGitBlob(baseRef, cssPath, cwd);

  return formatSizeLine({
    binary,
    baseBinary,
    js,
    baseJs: baseJsBuf ? measureBuffer(baseJsBuf) : null,
    css,
    baseCss: baseCssBuf ? measureBuffer(baseCssBuf) : null,
  });
}

function parseArgs(argv) {
  const opts = {};
  const flags = {
    "--binary": "binaryPath",
    "--base-binary": "baseBinaryPath",
    "--base": "baseRef",
    "--js": "jsPath",
    "--css": "cssPath",
    "--cwd": "cwd",
  };
  for (let i = 0; i < argv.length; i += 1) {
    const key = flags[argv[i]];
    if (key && i + 1 < argv.length) {
      opts[key] = argv[i + 1];
      i += 1;
    }
  }
  return opts;
}

const isMain = process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url);
if (isMain) {
  console.log(buildSizeLine(parseArgs(process.argv.slice(2))));
}
