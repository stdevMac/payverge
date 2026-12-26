# Acceptance tests

Three tests of a whole self-hosted server, each a separate job of
`.github/workflows/acceptance.yml` (weekly and by hand):

| Test | Script | Proves |
|---|---|---|
| [Zero accounts](#zero-accounts) | `zero-accounts.sh` | A fresh install runs a restaurant without any third-party account |
| [Upgrade and rollback](#upgrade-and-rollback) | `upgrade-rollback.sh` | An owner on a published release can upgrade, go back by restoring the backup from before it, and upgrade again |
| [Busy night](#busy-night) | `busy-night.sh` | A full restaurant on 2 CPUs and 4 GB loses no order and stays fast |

## Zero accounts

Proves a fresh self-host install runs a restaurant end to end with **no
third-party accounts**: no payment provider, no email provider (the `log`
provider), no S3 (local storage), no AI key, no analytics.

### Scripts

| File | Purpose |
|---|---|
| `zero-accounts.sh` | The acceptance flow. Compose mode (default) or `--target` mode. |
| `compose.acceptance.yml` | Overlay on `deploy/docker-compose.yml` + `deploy/docker-compose.build.yml`: tags images `payverge-*:oss-accept` and binds Caddy to `127.0.0.1` only. |
| `boot-native.sh` | Starts a natively built backend in `--production` mode with only generated secrets and a PostgreSQL connection. Used by the PR CI job. |

### Compose mode (weekly workflow, `.github/workflows/acceptance.yml`)

```bash
scripts/acceptance/zero-accounts.sh            # build, boot, test, tear down
scripts/acceptance/zero-accounts.sh --keep     # leave the stack running
scripts/acceptance/zero-accounts.sh --no-build # reuse payverge-*:oss-accept images
```

Needs Docker with Compose v2, `curl`, `jq`, `openssl`. Generates a throwaway
`.env` (`DOMAIN=localhost`, random admin/DB/JWT/plugin secrets,
`EMAIL_PROVIDER=log`, backup profile off) under a temp dir, runs compose with a
scrubbed environment (only `PATH`, `HOME` and the `DOCKER_*` client settings) so
variables exported in your shell cannot override that file, and uses a unique
project name (`ACCEPTANCE_PROJECT`, default `oss-acceptance-<pid>`). Caddy
listens on `127.0.0.1:${ACCEPTANCE_HTTP_PORT:-28080}` and
`127.0.0.1:${ACCEPTANCE_HTTPS_PORT:-28443}` (internal CA, so requests use
`curl -k`). Teardown (`down -v`) runs from a trap unless `--keep`; on failure
the backend log is printed first. Images are left tagged `:oss-accept` for
`--no-build` reruns.

### Target mode (PR CI job `boot-zero-accounts` in `ci.yml`)

```bash
export ACCEPTANCE_STATE=/tmp/payverge-acceptance DB_PASSWORD="$PGPASSWORD"  # empty PG18 db "payverge"
(cd backend && go build -o /tmp/payverge-backend ./cmd/app)
PAYVERGE_BIN=/tmp/payverge-backend scripts/acceptance/boot-native.sh start
set -a; source "$ACCEPTANCE_STATE/boot.env"; set +a
scripts/acceptance/zero-accounts.sh --target http://127.0.0.1:8080 \
  --backend-log "$ACCEPTANCE_STATE/backend.log" \
  --restart-cmd "scripts/acceptance/boot-native.sh restart"
scripts/acceptance/boot-native.sh stop
```

No images, no Docker-in-Docker. The frontend smoke is skipped in this mode.

### What each step proves

1. `GET /api/v1/health/ready` and `GET /api/v1/instance`: booted, no `billing_mode` field.
2. Admin login with the bootstrap `ADMIN_EMAIL`/`ADMIN_PASSWORD`.
3. Create a business: no plan step, no paywall.
4. Upload a menu photo and fetch the same bytes back via `/media/...` (local storage driver).
5. Menu category and item (with the photo), then a table.
6. Guest routes `/api/v1/guest/table/:code` and `/menu` show the item.
7. Staff SSE stream opened **before** a guest order; `order.created` must arrive.
8. The order is on the orders list.
9. Cash settlement: open a cash-register session, record a cash
   alternative payment, bill becomes `paid`.
10. Email: the `log` provider records deliveries after settlement with no
    failures. A guest receipt to an unbound address must be refused (403,
    `receipt_recipient_unbound`): the anti-relay rule, not a bug.
11. Frontend smoke (compose mode): `/` and `/es` serve the venue or the
    venue directory (200), or redirect to `/dashboard` while nothing is
    published; `/?invite_code=...` redirects to `/dashboard` keeping its
    query; `/pricing` is 404; `/dashboard`, `/staff/login` and
    `/t/<code>` return 200, embed `window.__PAYVERGE_ENV__` with this
    instance's `PUBLIC_URL`, and never mention `payverge.io`. There is no
    `/login` route in the frontend.
12. Upgrade: `compose up -d` again plus `compose restart` (or `--restart-cmd`)
    keeps the business, menu, order, bill and photo.

## Upgrade and rollback

```bash
scripts/acceptance/upgrade-rollback.sh            # build, run, tear down
scripts/acceptance/upgrade-rollback.sh --keep     # leave the installation running
scripts/acceptance/upgrade-rollback.sh --no-build # reuse the images of an earlier run
UPGRADE_FROM_VERSION=1.2.0 scripts/acceptance/upgrade-rollback.sh # start from 1.2.0, not 1.3.1
```

Needs Docker with Compose v2, `curl`, `git`, `jq`, `openssl`, `python3` and a
connection to GitHub (the release is public, no login). It listens on
`127.0.0.1:28081` and `127.0.0.1:28444`, in its own compose project and a
temporary directory. It can run next to a real installation.

**How the upgrade is done.** The way an owner does it: `bash install.sh
--version X` in the install directory, with the installer that the old release left there.
That installer reads releases from `PAYVERGE_RELEASES_URL`. The script serves a
release page on this machine over https with a throwaway certificate; it holds
the `deploy/` files of this checkout, packed like a real release. Version
`99.0.0-acceptance` is never published, so the installer cannot pull its images
and uses the ones the script built and tagged with that version. The backup, the
checksum, the file replacement and the restart are the installer's own. Not
covered: the image download and the cosign signature of a real release.

**How the rollback is done.** The steps in
[deploy/README.md](../../deploy/README.md#upgrades): stop the app, set
`PAYVERGE_VERSION` back, restore the set the installer took before the upgrade,
start, and run `install.sh --version OLD` last for the old deploy files. The down
migrations are not used: they are not a documented way back.

1. Install the old release with the `install.sh` of its GitHub release, with an
   `OPENROUTER_API_KEY` that is obviously fake: the server must start with AI
   configured.
2. Create data on it over its API: venue, menu with a photo, nine tables, a
   manager and a server who are signed in, an unanswered invitation, an extra
   permission (it signs the server out on purpose, who comes back with a sign-in
   link), an open bill with an order in the kitchen, a partly paid bill, a paid
   bill, a refunded one, an order that waits for approval, one cancelled by staff,
   one cancelled because its only dish was voided, an inventory item, an open cash
   drawer, saved alert settings and a reservation.
3. Upgrade. A new backup set must exist, pass its checksums and hold the bills;
   the containers must be healthy on the new version; the database must be at the
   newest migration of this checkout; `install.sh --check` must exit 0. The
   cookies from before must still sign everyone in. A snapshot of all of the above
   through the API, plus row counts and sums from the database, must equal the one
   taken before. What the release changes on purpose is checked by itself: bills
   are numbered from 1 in the order they were created, the reason of the void is
   only in the bill history, and the first stock is an opening movement. To show
   that the comparison works, one cent is taken from a payment: it must be
   noticed. Guest bill link, printed table addresses, invitation link, photo and
   saved page addresses must open, and a request for a script of the old build must
   not end in a server error. Then the waiting order is approved, the partly paid
   bill is finished with exactly the rest, and a new order is approved and paid.
4. Write with the new version: a second round, a dish taken off by the manager
   (refused until the owner has set a PIN for them),
   the same refused to the server (`manager_required`), a refund, the notice that
   food is ready, a new password (the other device is signed out), a staff
   sign-in link.
5. Try to go back without a restore. `install.sh --version OLD --allow-downgrade`
   must refuse with a plain message, with the same containers still running and no
   new backup. With the version set back by hand, the old backend must stop with
   the documented `no migration found for version N` and change nothing.
6. Go back with the restore. The snapshot must equal the one from step 2, and the
   bill from after the upgrade must be gone. The old password signs in and the
   later one does not; devices that were not used since then are still signed in.
   Bill lists, order lists, bill history, alerts, drawer and a new sign-in link
   must work on the old release, and a new order can be paid.
7. Upgrade again, compare again, accept the invitation from step 2 and pay one
   more order.

The weekly run does this from 1.2.0 and from 1.3.1. Step 5 is skipped when both
versions have the same migrations. When a release adds a migration, add what it
changes in existing data to `intended_changes` in the script, and the releases
before it to `schema_of_release` in `deploy/install.sh`.

## Busy night

```bash
scripts/acceptance/busy-night.sh            # build, boot, play, tear down
scripts/acceptance/busy-night.sh --no-build # reuse payverge-*:oss-accept images
```

Needs Docker with Compose v2, `curl`, `openssl` and Node (`.nvmrc`), no
packages. It listens on `127.0.0.1:28082` and `127.0.0.1:28445`.

**The server.** `compose.busy-night.yml` puts every container on CPUs 0 and 1
(`cpuset`), so that together they have two CPUs. The memory limits of
`deploy/docker-compose.yml` add up to 4 GB and swap is off. The script reads the
limits back from Docker and stops if one is missing. On Linux with four CPUs the
phones run on the other two; on a smaller machine they share, and the times are
too high.

**The night** (`busy-night-load.mjs`). 40 tables, 60 dishes, 120 phones on one
address, 6 dashboards. The phones arrive within 90 seconds, open the page, the
menu, the bill and the live stream, ask for a price after each change of the
cart, order, and read their bill again when it changes. The dashboards keep a
live stream and list bills, orders, reservations, tables and alerts as the real
one does; the staff approve each order, move it through the kitchen, and settle
bills in cash. Each phone orders once in five minutes (24 orders a minute); then
come 45 more orders in one minute, about one per table. The rate limits have
their default values.

The phones accept only certificates of the CA that Caddy made for `localhost`,
read from its container. Without that file the test stops before the night.

After two minutes the backend container is restarted while eight orders are on
their way. One reply in ten is also cut off on purpose, and the phone repeats the
order with the same key.

**It fails when**

- an order that a phone sent is missing in the database, exists twice, or has
  another number or bill than the phone was told;
- a bill is not the sum of the orders its guests sent, plus tax, or shows another
  total in the dashboard, or another paid amount than the staff took;
- any answer is 429 at any time, or 500 or more outside the restart (from the
  request to restart until 5 seconds after the backend is ready again; errors in
  that window are counted and printed);
- 95% of orders take more than 1.5 s, or 95% of menus more than 1 s;
- a phone or a dashboard is not live again 135 s after the restart (a page that
  got an error from the proxy waits up to 120 s before it tries again), or a
  dashboard misses an order of the rush;
- the backend ends the night more than 300 MB above where it was a minute after
  the restart, uses more than 1200 MB, runs out of memory or crashes. Eight
  minutes show a fast leak, not a slow one.

The script prints a table of times for each kind of request, the busiest minute
next to which the rate limits can be read, and the memory. The limits are the
goals we set, not measurements: after the first runs on the GitHub runner, write
the measured numbers here and tighten the limits if there is much room. All can
be changed for one run through the environment (`--help`).
