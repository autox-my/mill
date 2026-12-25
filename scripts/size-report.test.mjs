import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { execFileSync } from "node:child_process";
import {
  formatBytes,
  formatDelta,
  measureBuffer,
  measureFile,
  formatSizeLine,
  buildSizeLine,
} from "./size-report.mjs";

test("formatBytes formats bytes, KB, and MB cleanly", () => {
  assert.equal(formatBytes(0), "0 B");
  assert.equal(formatBytes(512), "512 B");
  assert.equal(formatBytes(1024), "1.0 KB");
  assert.equal(formatBytes(33969), "33.2 KB");
  assert.equal(formatBytes(433949), "423.8 KB");
  assert.equal(formatBytes(17 * 1024 * 1024 + 409600), "17.4 MB");
});

test("formatDelta formats zero, positive, and negative deltas", () => {
  assert.equal(formatDelta(0), "+0 B");
  assert.equal(formatDelta(256), "+256 B");
  assert.equal(formatDelta(-256), "-256 B");
  assert.equal(formatDelta(1536), "+1.5 KB");
  assert.equal(formatDelta(-2 * 1024 * 1024), "-2.0 MB");
});

test("measureBuffer computes raw and deterministic level-9 gzip sizes", () => {
  const input = Buffer.from("export const hello = 'mill';\n".repeat(100), "utf8");
  const measured = measureBuffer(input);
  assert.equal(measured.raw, input.length);
  assert.ok(measured.gzip > 0 && measured.gzip < measured.raw);
});

test("formatSizeLine renders binary, JS, and CSS sizes with and without deltas", () => {
  const withBase = formatSizeLine({
    binary: { raw: 18_245_222 },
    baseBinary: { raw: 18_245_222 },
    js: { raw: 433_949, gzip: 134_656 },
    baseJs: { raw: 432_925, gzip: 134_144 },
    css: { raw: 33_969, gzip: 7_475 },
    baseCss: { raw: 34_481, gzip: 7_575 },
  });
  assert.equal(
    withBase,
    "- **Sizes:** Go binary `17.4 MB` (`+0 B`) · JS `423.8 KB` (`131.5 KB` gzip, `+512 B` gzip) · CSS `33.2 KB` (`7.3 KB` gzip, `-100 B` gzip)"
  );

  const withoutBase = formatSizeLine({
    binary: { raw: 18_245_222 },
    baseBinary: null,
    js: { raw: 433_949, gzip: 134_656 },
    baseJs: null,
    css: { raw: 33_969, gzip: 7_475 },
    baseCss: null,
  });
  assert.equal(
    withoutBase,
    "- **Sizes:** Go binary `17.4 MB` · JS `423.8 KB` (`131.5 KB` gzip) · CSS `33.2 KB` (`7.3 KB` gzip)"
  );

  const missingBinary = formatSizeLine({
    binary: null,
    baseBinary: { raw: 18_245_222 },
    js: { raw: 433_949, gzip: 134_656 },
    baseJs: null,
    css: null,
    baseCss: null,
  });
  assert.equal(
    missingBinary,
    "- **Sizes:** Go binary `N/A` · JS `423.8 KB` (`131.5 KB` gzip) · CSS `N/A`"
  );
});

test("measureFile and buildSizeLine compute exact deltas against a git base commit", () => {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "mill-size-report-"));
  try {
    const git = (args) =>
      execFileSync("git", args, {
        cwd: tmp,
        stdio: ["ignore", "pipe", "pipe"],
        env: {
          ...process.env,
          GIT_AUTHOR_NAME: "Test",
          GIT_AUTHOR_EMAIL: "test@example.com",
          GIT_COMMITTER_NAME: "Test",
          GIT_COMMITTER_EMAIL: "test@example.com",
        },
      })
        .toString("utf8")
        .trim();

    git(["init"]);
    fs.mkdirSync(path.join(tmp, "internal/webui/dist/assets"), { recursive: true });
    fs.mkdirSync(path.join(tmp, "build"), { recursive: true });

    const baseJs = "console.log('base');\n".repeat(40);
    const baseCss = "body { color: #111; }\n".repeat(20);
    fs.writeFileSync(path.join(tmp, "internal/webui/dist/assets/app.js"), baseJs);
    fs.writeFileSync(path.join(tmp, "internal/webui/dist/assets/app.css"), baseCss);
    git(["add", "."]);
    git(["commit", "-m", "base"]);
    const baseSha = git(["rev-parse", "HEAD"]);

    // Update JS/CSS and create head + base binaries
    fs.writeFileSync(
      path.join(tmp, "internal/webui/dist/assets/app.js"),
      baseJs + "export const extra = Math.random().toString(36);\n"
    );
    fs.writeFileSync(path.join(tmp, "internal/webui/dist/assets/app.css"), baseCss);
    fs.writeFileSync(path.join(tmp, "build/mill-base"), Buffer.alloc(1024 * 1024, 1));
    fs.writeFileSync(path.join(tmp, "build/mill"), Buffer.alloc(1024 * 1024 + 2048, 2));

    assert.equal(measureFile(path.join(tmp, "does-not-exist")), null);

    const line = buildSizeLine({
      cwd: tmp,
      binaryPath: "build/mill",
      baseBinaryPath: "build/mill-base",
      baseRef: baseSha,
      jsPath: "internal/webui/dist/assets/app.js",
      cssPath: "internal/webui/dist/assets/app.css",
    });

    assert.match(line, /^- \*\*Sizes:\*\* Go binary `1\.0 MB` \(`\+2\.0 KB`\) · JS `/);
    assert.match(line, /CSS `[^`]+` \(`[^`]+` gzip, `\+0 B` gzip\)$/);
  } finally {
    fs.rmSync(tmp, { recursive: true, force: true });
  }
});
