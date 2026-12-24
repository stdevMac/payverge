#!/usr/bin/env node
// Contract for the public reader docs: every relative link resolves, every
// heading anchor exists, every promptfoo command uses the release that
// evals/promptfoo/runner.sh pins, and copied values (volume names, the
// failed-email alert, default rate limits) match their source.
//
// Run from the repository root:
//   node --test scripts/ci/docs_links_contract.test.mjs
//
// On a branch where a linked page is still being written elsewhere, list the
// repo-relative paths that may be missing (comma-separated) in
// DOCS_LINKS_ALLOW_MISSING. The integrated tree runs with that variable unset.

import assert from "node:assert/strict";
import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");

const SCOPE = [
  "README.md",
  "AGENTS.md",
  "CLAUDE.md",
  "deploy/README.md",
  "docs/README.md",
  "docs/AUTH_SYSTEM.md",
  "docs/ONBOARDING.md",
  "docs/code-tour.md",
  "docs/telegram-plugin-runbook.md",
  "docs/CODEMAPS",
  "docs/agents",
  "docs/ai",
  "docs/api",
  "docs/architecture",
  "docs/adr",
  "docs/runbooks",
  "docs/self-hosting",
  "evals/promptfoo/README.md",
];

const allowMissing = new Set(
  (process.env.DOCS_LINKS_ALLOW_MISSING ?? "")
    .split(",")
    .map((item) => item.trim().replace(/\/$/, ""))
    .filter(Boolean),
);

function scopedFiles() {
  return SCOPE.flatMap((rel) => {
    const abs = path.join(ROOT, rel);
    if (!existsSync(abs)) return [];
    if (statSync(abs).isDirectory()) {
      return readdirSync(abs)
        .filter((name) => name.endsWith(".md"))
        .sort()
        .map((name) => path.join(abs, name));
    }
    return [abs];
  });
}

// GitHub's heading slug: lower-case, drop punctuation, spaces become hyphens,
// repeated headings get -1, -2, ...
function slugify(text) {
  return text
    .replace(/\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/<[^>]+>/g, "")
    .trim()
    .toLowerCase()
    .replace(/[^\p{L}\p{N}\p{M} _-]/gu, "")
    .replace(/ /g, "-");
}

function anchorsOf(markdown) {
  const seen = new Map();
  const anchors = new Set();
  let fenced = false;
  for (const line of markdown.split("\n")) {
    if (/^\s*(```|~~~)/.test(line)) {
      fenced = !fenced;
      continue;
    }
    if (fenced) continue;
    const match = /^(#{1,6})\s+(.*?)\s*#*\s*$/.exec(line);
    if (!match) continue;
    const base = slugify(match[2]);
    const count = seen.get(base) ?? 0;
    seen.set(base, count + 1);
    anchors.add(count === 0 ? base : `${base}-${count}`);
  }
  return anchors;
}

function* relativeLinks(markdown) {
  let fenced = false;
  const lines = markdown.split("\n");
  for (let i = 0; i < lines.length; i += 1) {
    const line = lines[i];
    if (/^\s*(```|~~~)/.test(line)) {
      fenced = !fenced;
      continue;
    }
    if (fenced) continue;
    const prose = line.replace(/`[^`]*`/g, "");
    for (const match of prose.matchAll(/\]\(\s*<?([^)\s>]+)>?(?:\s+"[^"]*")?\s*\)/g)) {
      const raw = match[1];
      if (/^(https?:|mailto:|tel:)/.test(raw)) continue;
      yield { raw, line: i + 1 };
    }
  }
}

test("public docs: relative links and anchors resolve", () => {
  const files = scopedFiles();
  assert.ok(files.length > 20, `expected the reader docs in scope, found ${files.length}`);
  const broken = [];
  for (const file of files) {
    const markdown = readFileSync(file, "utf8");
    const where = path.relative(ROOT, file);
    for (const { raw, line } of relativeLinks(markdown)) {
      const [target, anchor] = raw.split("#");
      const abs = target ? path.resolve(path.dirname(file), decodeURIComponent(target)) : file;
      const rel = path.relative(ROOT, abs);
      if (rel.startsWith("..")) {
        broken.push(`${where}:${line} -> ${raw} (outside the repository)`);
        continue;
      }
      if (!existsSync(abs)) {
        if (!allowMissing.has(rel)) broken.push(`${where}:${line} -> ${raw} (missing)`);
        continue;
      }
      if (!anchor) continue;
      if (/^L\d+(-L\d+)?$/.test(anchor)) continue;
      if (!rel.endsWith(".md") || statSync(abs).isDirectory()) {
        broken.push(`${where}:${line} -> ${raw} (anchor on a non-Markdown target)`);
        continue;
      }
      if (!anchorsOf(readFileSync(abs, "utf8")).has(anchor)) {
        broken.push(`${where}:${line} -> ${raw} (no such heading)`);
      }
    }
  }
  assert.deepEqual(broken, [], `broken links:\n${broken.join("\n")}`);
});

test("promptfoo commands in docs and configs use the pinned release", () => {
  const runner = readFileSync(path.join(ROOT, "evals/promptfoo/runner.sh"), "utf8");
  const pin = /promptfoo@(\d+\.\d+\.\d+)/.exec(runner);
  assert.ok(pin, "runner.sh must pin a promptfoo release");
  const pinned = `promptfoo@${pin[1]}`;

  const configDir = path.join(ROOT, "evals/promptfoo/configs");
  const configs = readdirSync(configDir)
    .filter((name) => name.endsWith(".yaml"))
    .map((name) => path.join(configDir, name));
  const offenders = [];
  for (const file of [...scopedFiles(), ...configs]) {
    const lines = readFileSync(file, "utf8").split("\n");
    lines.forEach((line, i) => {
      if (!/\bpromptfoo(@\S+)?\s+(eval|validate|view)\b/.test(line)) return;
      if (/PROMPTFOO_CMD|runner\.sh/.test(line)) return;
      if (!line.includes(pinned)) offenders.push(`${path.relative(ROOT, file)}:${i + 1}: ${line.trim()}`);
    });
  }
  assert.deepEqual(offenders, [], `use ${pinned}:\n${offenders.join("\n")}`);
});

// `docker run -v` creates a missing volume, so a wrong name in a backup command
// saves an empty archive and reports success.
test("volume names in the docs exist in a compose file", () => {
  const real = new Set();
  for (const file of ["docker-compose.yml", "deploy/docker-compose.yml"]) {
    const text = readFileSync(path.join(ROOT, file), "utf8");
    const project = /^name: (\S+)$/m.exec(text)[1];
    const block = /^volumes:\n((?:(?: .*|#.*)?\n)+)/m.exec(text)[1];
    for (const [, key] of block.matchAll(/^ {2}([\w-]+):/gm)) real.add(`${project}_${key}`);
  }
  assert.ok(real.has("payverge_storage") && real.has("payverge-dev_backend_storage"), [...real].join(", "));
  const wrong = scopedFiles().flatMap((file) =>
    [...readFileSync(file, "utf8").matchAll(/\bpayverge(?:-dev)?_\w*(?:storage|data|postgres)\w*/g)]
      .filter(([name]) => !real.has(name))
      .map(([name]) => `${path.relative(ROOT, file)}: ${name}`),
  );
  assert.deepEqual(wrong, []);
});

test("the alert runbook shows the shipped failed-email expression", () => {
  const rules = readFileSync(path.join(ROOT, "deploy/monitoring/alerts.yml"), "utf8");
  const rule = /- alert: PayvergeEmailDeadLetters\n[\s\S]*?expr: >-\n([\s\S]*?)\n\s+labels:/.exec(rules);
  assert.ok(rule, "PayvergeEmailDeadLetters must exist in deploy/monitoring/alerts.yml");
  const flat = (text) => text.replace(/\s+/g, " ").trim();
  const runbook = readFileSync(path.join(ROOT, "docs/runbooks/alerts.md"), "utf8");
  const shown = [...runbook.matchAll(/```promql\n([\s\S]*?)```/g)].map(([, expr]) => flat(expr));
  assert.ok(shown.includes(flat(rule[1])), `docs/runbooks/alerts.md must show: ${flat(rule[1])}`);
});

test("AGENTS.md states the default rate limits from the code", () => {
  const go = readFileSync(path.join(ROOT, "backend/internal/middleware/guest_rate_limits.go"), "utf8");
  const value = (name) => new RegExp(`\\b${name}\\s*=\\s*(\\d+)`).exec(go)[1];
  const agents = readFileSync(path.join(ROOT, "AGENTS.md"), "utf8");
  const global = `${value("GlobalRequestsPerMinute")} req/min per IP in every mode`;
  assert.equal(agents.split(global).length - 1, 2, `AGENTS.md must say "${global}" in both places`);
  const staff = `Staff sign-in: ${value("StaffAuthRequestsPerMinute")} req/min, burst ${value("StaffAuthBurst")}`;
  assert.ok(agents.includes(staff), `AGENTS.md must say "${staff}"`);
});

test("docs never send an operator to a setting or port the deploy stack refuses", () => {
  const read = (rel) => readFileSync(path.join(ROOT, rel), "utf8");
  // Only Caddy publishes ports: the backend's 8080 is not on the host.
  assert.doesNotMatch(read("docs/runbooks/alerts.md"), /(127\.0\.0\.1|localhost):8080/);
  // validateCookieDomain refuses a parent domain.
  const cookie = read("docs/self-hosting/configuration.md").split("\n").find((l) => l.startsWith("| `COOKIE_DOMAIN`"));
  assert.match(cookie, /refuses to start with a parent domain/);
  assert.doesNotMatch(cookie, /Set a parent domain/);
  // enforceProductionSettlementChain refuses a testnet RPC in production.
  const usdc = read("docs/self-hosting/payments.md").split("## USDC on Base")[1];
  assert.match(usdc, /production install accepts only Base mainnet/);
  // Production needs more than a key and a webhook secret for Resend: the README
  // points to the recipe, which email_docs_test.go runs through the preflight.
  assert.match(read("README.md"), /Resend needs[^)]*every other setting in its\s+\[recipe\]\(docs\/self-hosting\/email\.md#resend\)/);
});

test("the demo's cron example logs where the crontab's own user can write", () => {
  const jobs = readFileSync(path.join(ROOT, "deploy/demo/cron.example"), "utf8")
    .split("\n")
    .filter((line) => /^\S+ \S+ \S+ \S+ \S+ \//.test(line));
  assert.equal(jobs.length, 2);
  for (const job of jobs) assert.match(job, />>\$HOME\/[\w.-]+ 2>&1$/);
});
