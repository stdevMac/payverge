# Upgrades

Payverge ships as versioned images (`ghcr.io/stdevmac/payverge-backend` and
`-frontend`) plus a deploy bundle per release. The version your instance runs
is `PAYVERGE_VERSION` in `.env`. The command reference is in
[deploy/README.md](../../deploy/README.md#upgrades).

## Choosing a version policy

- **Pinned (recommended).** The installer writes the exact version, for
  example `PAYVERGE_VERSION=1.2.3`. Nothing changes until you upgrade.
- **`latest`.** Every `docker compose pull` moves you to the newest release,
  including its database migrations. Fine for a trial, risky for a restaurant
  in service.

## Before you upgrade

1. Read the release notes for every version between yours and the target. A
   release can add a required setting or change a default.
2. Upgrade outside service hours. The backend restarts and runs migrations;
   expect a minute or two of downtime.
3. Make sure a backup will be taken (the installer does it) and that the
   previous night's set was copied off the server.

## Upgrading

<!-- x-release-please-start-version -->
```sh
cd /opt/payverge                 # the install directory
bash install.sh --version 1.4.0
```
<!-- x-release-please-end -->

The installer takes a backup set with the old version, and stops with
everything unchanged if that backup fails. It then replaces the release files
(`docker-compose.yml`, the Caddy files, `backup/`, `install.sh`, `README.md`),
pins the new version, pulls and starts. Your `.env` and any
`docker-compose.override.yml` are kept.

By hand, or for a build-from-source install, see
[deploy/README.md](../../deploy/README.md#upgrades) and
[Build from source](../../deploy/README.md#build-from-source).

After the upgrade:

```sh
bash install.sh --check
```

It says whether every part works and names the next step if one does not.

Then reload every open dashboard, kitchen and staff tab, so that none keeps
running the old version. A dashboard left open from 1.2.0, for example, cannot
take the full amount of a bill while guests hold shares of it.

## Rolling back

Migrations only go forward, and an older backend refuses to start on a newer
schema. So a rollback is a restore of the set taken **before** the upgrade,
with `PAYVERGE_VERSION` set back to the old version. Anything written after
the upgrade is lost. The exact commands are in
[deploy/README.md](../../deploy/README.md#upgrades); name the set explicitly
(`daily/<time>`), because `latest` may already be a post-upgrade set.

Running `install.sh` with an older `--version` is not a rollback, so it is
refused before anything changes. The restore steps do not need the installer.
Use `--allow-downgrade` only when you know that the older release can run on
the current database. The installer compares the two while the app still runs:
when a newer release has migrated the database, it refuses with this flag too
and shows the commands of the restore. It cannot compare when PostgreSQL is
stopped.

**Between 1.2.0, 1.3.0 and 1.3.1, no restore is needed.** These releases have the
same database, so you can go back and keep everything recorded since the upgrade:

```sh
bash install.sh --version 1.2.0 --allow-downgrade
```

From 1.4.0 or later, or back to a version before 1.2.0, restore the backup.

If you use AI through OpenRouter, two things differ on 1.2.0. Its backend does
not start with a model it does not know, so first delete any
`OPENROUTER_MODEL_*` line in `.env` that names a newer model. And OpenRouter no
longer serves the text models 1.2.0 uses, so AI features do not answer until you
upgrade again.

1.2.0 reads everything the newer release wrote; money, bills and orders stay the
same. A few things look different until you upgrade again:

- **Bill history** calls a recorded payment "Bill activity". A void or refund
  that Payverge refused is listed as `void_refused` or `refund_refused`; it took
  nothing off the bill.
- **Food is ready** notices stop, and those already in the staff inbox stay there.
  If you save the alert settings on 1.2.0, this notice is switched on again after
  the next upgrade.
- **Orders that wait for approval on a paid bill** are not in the list of live
  orders on 1.2.0. Approve or decline them before you go back.
- **Kitchen notes** about a choice missing in a bundle stay in English
  ("Not chosen: ...").
- **Cooks who may only mark dishes as sold out** cannot do it on 1.2.0.
- **A corrected sign-up address** must be entered again: 1.2.0 does not accept the
  confirmation link that was sent to it.

**Going back to 1.0.3 or older needs that backup.** The first release after
1.0.3 contains the first numbered database migration (`000001`). Once it has
run, a 1.0.0 to 1.0.3 backend stops at startup with `VerifySchemaAtVersion:
expected no schema_migrations row at head 0, got 1`. Setting
`PAYVERGE_VERSION` back is not enough: restore the backup taken before the
upgrade. The migration itself needs nothing from you: it widens the list of
allowed marketing statuses, changes no row, and runs when the new backend
starts.

The release after 1.1.0 contains the second one (`000002`), so the same applies
when going back to 1.1.0: restore the backup taken before the upgrade. Without
it, the 1.1.0 backend stops at startup with `migration failed: no migration
found for version 2: read down for version 2 .: file does not exist`. It adds
empty columns (guest consent dates, fiscal documents, cash movements, assistant
conversations), replaces two indexes and adds one. It also changes existing rows
in two cases:

- **Daily briefing.** Someone who had unsubscribed from emails kept getting it.
  It is turned off for them; they can turn it on again on the account page. Only
  accounts created with all emails on, such as the first administrator, can be
  recognised. An account made on the sign-up page kept no sign of an earlier
  unsubscribe, so that person has to unsubscribe again.
- **Telegram.** The bot token is removed from old Telegram errors stored in the
  database. Backups made before the upgrade can still contain it: if one may
  have been seen by others, replace the token with BotFather.

Assistant conversations from before the upgrade do not say who started them, so
only the venue's owner can open them.

**Going back to 1.3.1 or older from 1.4.0 or later needs the backup too**; the
installer of those releases refuses `--allow-downgrade`. If you set the version
back by hand without the restore, the older backend stops at startup with
`migration failed: no migration found for version 3`. Migration `000003` numbers the
bills of each venue in the order they were created, and stores rates and dates
that reports need. It changes no amount of a bill, payment or order. Three things
look different for the past:

- **Stock.** The stock an item was created with is now an "opening" movement
  instead of a correction.
- **Voids.** A reason that staff wrote for a void before 1.3.0 is removed from the
  cancelled order, where the guest could read it. It stays in the bill history.
- **Provider refunds and disputes** from before the upgrade have no stored date.
  They stay on the day of the sale. One of those disputes that you win later adds
  the money on the day of the win.

From 1.4.0 on, staff and guests see other numbers, a print setting is new, and
managers need a PIN:

- **PINs.** Managers, and anyone else who may refund, need their own PIN for a void,
  a refund or a cancelled order that the kitchen accepted. Set them in Team before
  you upgrade. Without one they can choose it with a code sent by email; if the
  server sends no email, the owner sets it.
- **Bill numbers** count from 1 in each venue. Screens, receipts, tickets,
  emails, exports and the text a payment provider shows use this number, also
  for bills from before the upgrade. The search and "Issue invoice" by number
  expect it as well. A receipt that was printed or sent earlier still carries
  the old long number. The reports export keeps that one in "Bill Number" and
  adds the new one in its last column, "Bill On Screen". The payment export has two
  new last columns, "Refunded Amount" and "Timezone".
- **Order numbers** start again at 1 in each venue with the first order after the
  upgrade. Earlier orders keep theirs, so a low number can appear twice in the
  history.
- **Language of printed tickets.** Receipts and kitchen tickets that print on
  their own followed the menu language. Existing venues keep that until someone
  picks a language under Printers, except that a Spanish menu in Argentina now
  prints in Argentine Spanish. New venues start with the language of the
  dashboard in which they were created.

It writes the whole table of bills once, so it takes longer than the earlier ones:
about half a minute for 300,000 bills on a laptop. The database needs free
disk space of about the size of that table, with its indexes, while it runs.

### If the upgrade was interrupted

When the server or the database stops while `000003` runs, the backend can
refuse to start with `database is in dirty state at migration version 3`. The
whole migration is one transaction, so it was applied completely or not at all.
Look for one of its columns, in the install directory:

```sh
docker compose exec postgres sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c "SELECT display_number FROM bills LIMIT 1"'
```

- No error (any number of rows): it was applied. Clear the mark:

  ```sh
  docker compose exec postgres sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c "UPDATE schema_migrations SET dirty = false WHERE version = 3"'
  ```

- `column "display_number" does not exist`: nothing was applied. Go back one
  version, and the backend runs it again:

  ```sh
  docker compose exec postgres sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c "UPDATE schema_migrations SET version = 2, dirty = false WHERE version = 3"'
  ```

Then start the backend with `docker compose up -d`. No data is lost either way.
For version 2, look for `issuer_tax_id` in `fiscal_receipts` instead and use 2 and
1 in place of 3 and 2. For any other migration, follow the
[recovery runbook](../runbooks/migration-dirty-recovery.md).

## PostgreSQL 18

Every public release runs PostgreSQL 18, so there is nothing to do. Only an
install from before 1.0.0 still has PostgreSQL 15 data: see
[postgresql-15.md](postgresql-15.md).

## Keeping your changes across upgrades

- Settings belong in `.env`.
- Service changes belong in `docker-compose.override.yml`. Compose reads it
  automatically unless `.env` sets `COMPOSE_FILE` (as `--build` does), in
  which case add it to that list.
- Do not edit `docker-compose.yml` or the Caddy files in place: an upgrade
  overwrites them.

## Security releases

Watch the repository's releases to hear about security fixes. Releases with a
security fix say so in their notes; upgrade to them promptly. See
[security.md](security.md).
