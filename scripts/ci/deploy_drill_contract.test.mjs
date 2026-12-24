#!/usr/bin/env node
// The restore drill and the off-site upload, as an operator runs them.
//
//   - docs/self-hosting/backups.md's drill .env lines, appended to a live .env,
//     give a stack that cannot reach the internet, sends no mail, holds no
//     provider key, runs no backup job and never uses the live project;
//   - "Moving to a new server" stops the apps and takes a set before copying;
//   - backup-offsite does not upload the sets backup.sh is still writing.
//
// Uses `docker compose config` only: no daemon, no containers. Run from anywhere:
//   node --test scripts/ci/deploy_drill_contract.test.mjs

import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import { cpSync, existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");
const read = (rel) => readFileSync(path.join(ROOT, rel), "utf8");
const PROVIDER_KEY = /(_API_KEY|_CLIENT_ID|_CLIENT_SECRET|SECRET_KEY|_DSN|SMTP_PASSWORD|SMTP_HOST|TOKEN|TOKEN_SHA256|RPC_URL|LLM_BASE_URL|VAPID_PRIVATE_KEY)$/;
// Needed to read the restored data, or only checked on incoming requests.
const KEPT = new Set(["JWT_SECRET_KEY", "PLUGIN_SECRET_KEY", "AWS_SECRET_KEY", "AWS_PROTECTED_SECRET_KEY", "METRICS_TOKEN", "HEALTH_DETAIL_TOKEN"]);

const LIVE_ENV = `COMPOSE_PROJECT_NAME=payverge
COMPOSE_PROFILES=backup,backup-offsite
DOMAIN=pay.example.com
DB_PASSWORD=db
JWT_SECRET_KEY=jwt
PLUGIN_SECRET_KEY=plugin
EMAIL_PROVIDER=resend
SMTP_USERNAME=user
STORAGE_DRIVER=s3
BACKUP_DIR=/mnt/live-backups
RCLONE_REMOTE=offsite:live
RCLONE_MODE=sync
PAYMENT_PROVIDER_STRIPE_ENABLED=true
WHATSAPP_ENABLED=true
COOKIE_DOMAIN=pay.example.com
`;

function composeConfig(extraEnv, withEveryKey = true) {
  const dir = mkdtempSync(path.join(os.tmpdir(), "payverge-drill-"));
  try {
    for (const file of ["docker-compose.yml", "docker-compose.drill.yml"]) {
      cpSync(path.join(ROOT, "deploy", file), path.join(dir, file));
    }
    // Every provider key the stack knows is set on the live server.
    const names = new Set([...read("deploy/docker-compose.yml").matchAll(/\$\{([A-Z0-9_]+)/g)].map(([, name]) => name));
    const keys = [...names].filter((name) => PROVIDER_KEY.test(name) && !LIVE_ENV.includes(`${name}=`));
    assert.ok(keys.includes("RESEND_API_KEY") && keys.includes("STRIPE_SECRET_KEY"));
    const live = LIVE_ENV + (withEveryKey ? keys.map((name) => `${name}=live-value\n`).join("") : "");
    writeFileSync(path.join(dir, ".env"), live + extraEnv);
    const out = execFileSync("docker", ["compose", "--profile", "*", "config", "--format", "json"], {
      cwd: dir,
      encoding: "utf8",
      // Not the caller's COMPOSE_* or provider variables: they would win over .env.
      env: { PATH: process.env.PATH, HOME: process.env.HOME },
    });
    return JSON.parse(out);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

function drillSection() {
  return /## Restore drill\n([\s\S]*?)\nWhat `restore` does/.exec(read("docs/self-hosting/backups.md"))[1];
}

test("the documented restore drill cannot reach guests, providers or the live stack", () => {
  const heredoc = /cat >>\.env <<'EOF'\n([\s\S]*?)\nEOF\n/.exec(drillSection());
  assert.ok(heredoc, "backups.md must append the drill lines to the drill's .env");
  const config = composeConfig(`${heredoc[1]}\n`);

  assert.equal(config.name, "payverge-drill");
  assert.equal(config.networks.edge.internal, true, "edge must have no route out");
  assert.equal(config.networks.db.internal, true);
  assert.notEqual(config.networks.edge.ipam.config[0].subnet, "172.30.0.0/24");
  for (const [name, service] of Object.entries(config.services)) {
    const open = Object.keys(service.networks ?? {}).filter((net) => !config.networks[net].internal);
    const off = JSON.stringify(service.entrypoint ?? "").includes("off in a restore drill");
    if (name === "caddy") assert.deepEqual(open, ["drill_front"]);
    else assert.ok(open.length === 0 || off, `${name} has a route out through ${open}`);
    for (const volume of service.volumes ?? []) {
      assert.ok(!String(volume.source).startsWith("/mnt/"), `${name} mounts the live ${volume.source}`);
    }
    for (const port of service.ports ?? []) assert.equal(port.host_ip, "127.0.0.1");
  }
  for (const job of ["backup", "backup-offsite"]) {
    assert.match(JSON.stringify(config.services[job].entrypoint), /off in a restore drill/);
  }

  const env = config.services.backend.environment;
  assert.equal(env.EMAIL_PROVIDER, "log");
  assert.equal(env.STORAGE_DRIVER, "local");
  assert.equal(env.PAYMENT_PROVIDER_STRIPE_ENABLED, "false");
  assert.equal(env.WHATSAPP_ENABLED, "false");
  assert.equal(env.PLUGIN_SECRET_KEY, "plugin", "restored credentials need the same key");
  const live = Object.keys(env).filter((name) => PROVIDER_KEY.test(name) && !KEPT.has(name) && env[name]);
  assert.deepEqual(live, [], "provider keys that reach the drill's backend");
  for (const name of ["FRONTEND_SENTRY_DSN", "POSTHOG_KEY"]) {
    assert.equal(config.services.frontend.environment[name], "");
  }
});

test("the drill's origin is the port Caddy publishes, and an operator can change both", () => {
  const section = drillSection();
  const lines = /cat >>\.env <<'EOF'\n([\s\S]*?)\nEOF\n/.exec(section)[1];
  const port = /^HTTPS_PORT=127\.0\.0\.1:(\d+)$/m.exec(lines)[1];
  assert.ok(section.includes(`open \`https://localhost:${port}\``), "backups.md must open the published port");
  const cases = [
    [lines, port],
    [lines.replace(/^DRILL_PUBLIC_URL=.*\n?/m, ""), port],
    [`${lines}\nHTTPS_PORT=127.0.0.1:9443\nDRILL_PUBLIC_URL=https://localhost:9443`, "9443"],
  ];
  for (const [extra, want] of cases) {
    const { backend, frontend, caddy } = composeConfig(`${extra}\n`).services;
    assert.deepEqual([...new Set(caddy.ports.filter((p) => p.target === 443).map((p) => p.published))], [want]);
    // Sign-in answers 403 to a browser on any other origin.
    for (const url of [backend.environment.PUBLIC_URL, backend.environment.APP_BASE_URL, frontend.environment.PUBLIC_URL]) {
      assert.equal(url, `https://localhost:${want}`);
    }
  }
  // The drill may share a host with a live stack behind another web server.
  const taken = [...read("deploy/README.md").matchAll(/^\s*HTTPS?_PORT=(?:[\d.]+:)?(\d+)$/gm)].map(([, p]) => p);
  assert.ok(taken.length >= 2);
  for (const [, p] of lines.matchAll(/^HTTPS?_PORT=127\.0\.0\.1:(\d+)$/gm)) {
    assert.ok(!taken.includes(p), `port ${p} is the live stack's in deploy/README.md`);
  }
});

test("a drill never appends to the live .env and always names its own project", () => {
  const section = drillSection();
  assert.match(section, /cp -RL \/opt\/payverge/, "-L: .env may be a link to the live file");
  for (const line of section.split("\n").filter((l) => l.startsWith("docker compose"))) {
    assert.match(line, /^docker compose -p payverge-drill /);
  }
  assert.ok(read("deploy/install.sh").includes(" docker-compose.drill.yml "), "install.sh must ship the overlay");
});

test("moving to a new server stops the old apps and takes a fresh set first", () => {
  const section = /### Moving to a new server\n([\s\S]*?)\n## /.exec(read("deploy/README.md"))[1];
  const order = [
    "docker compose stop backend frontend",
    "docker compose run --rm backup once",
    "docker compose --profile '*' stop",
    "restore latest --yes",
    "Point DNS at the new server",
  ].map((text) => section.indexOf(text));
  assert.ok(order.every((at) => at >= 0), order.join());
  assert.deepEqual(order, [...order].sort((a, b) => a - b));
  assert.doesNotMatch(section, /down -v/);
  assert.match(read("docs/self-hosting/backups.md").split("## Moving to a new server")[1], /Stop the\s+old server's backend and frontend first/);
});

test("backup-offsite uploads finished sets only", (t) => {
  const { command } = composeConfig("", false).services["backup-offsite"];
  const dir = mkdtempSync(path.join(os.tmpdir(), "payverge-offsite-"));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const bin = path.join(dir, "bin");
  const src = path.join(dir, "backups");
  for (const file of ["daily/20260101T000000Z/db.dump", "daily/20260101T000000Z/MANIFEST", "weekly/2026-W01/db.dump",
    ".partial-20260102T000000Z/db.dump", "weekly/2026-W02.tmp/db.dump"]) {
    mkdirSync(path.dirname(path.join(src, file)), { recursive: true });
    writeFileSync(path.join(src, file), "x");
  }
  mkdirSync(bin);
  // rclone records its arguments; a failing sleep ends the hourly loop.
  writeFileSync(path.join(bin, "rclone"), `#!/bin/sh\nprintf '%s\\n' "$@" >"${dir}/args"\n`, { mode: 0o755 });
  writeFileSync(path.join(bin, "sleep"), "#!/bin/sh\nexit 9\n", { mode: 0o755 });
  const script = command[0].replaceAll("$$", "$");
  // In the backups directory, so an unquoted pattern would expand.
  const run = spawnSync("/bin/sh", ["-ec", script], {
    cwd: src,
    encoding: "utf8",
    env: { PATH: `${bin}:/usr/bin:/bin`, RCLONE_REMOTE: "remote:x" },
  });
  assert.equal(run.status, 9, run.stderr);
  const args = readFileSync(path.join(dir, "args"), "utf8").trim().split("\n");
  assert.deepEqual(args, ["copy", "/backups", "remote:x", "--links", "--exclude", ".partial-*/**", "--exclude", "*.tmp/**"]);

  // The patterns themselves, with a real rclone when there is one.
  if (spawnSync("rclone", ["version"]).error) return;
  const dst = path.join(dir, "remote");
  execFileSync("rclone", ["--config", path.join(dir, "none.conf"), "copy", src, dst, ...args.slice(3)], { stdio: "pipe" });
  assert.deepEqual(readdirSync(dst).sort(), ["daily", "weekly"]);
  assert.deepEqual(readdirSync(path.join(dst, "weekly")), ["2026-W01"]);
  assert.ok(existsSync(path.join(dst, "daily/20260101T000000Z/MANIFEST")));
});
