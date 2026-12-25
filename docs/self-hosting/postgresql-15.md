# Moving a PostgreSQL 15 install to 18

**You need this page only if you installed Payverge before its first public
release (1.0.0).** Everyone else can skip it.

Every public release, from 1.0.0 on, runs PostgreSQL 18. A new install
starts on 18 and needs nothing from this page. It is for **installs from
before the first public release**, built from pre-release source, which run
PostgreSQL 15. A major version cannot read the other's data files, and the
backend refuses to start on any major other than the one its schema baseline
was taken on. Moving the data is a one-time step.

**Before you start.**

1. Keep a copy of the deploy files you run now (every file in the install
   directory except `backups/`; it includes `.env`, so keep it private).
   Releases before 1.0.0 were never published, so `install.sh --version`
   cannot download them again: this copy is how you roll back.

   The images matter as much as the files. A pre-release install may be
   pinned to `PAYVERGE_VERSION=1.0.0`, the tag the public release reuses, so
   the upgrade's pull replaces the images it runs. The 1.0.0 installer tags
   the cached images as `<version>-pg15` before it pulls (it prints the tag,
   or a warning when it cannot), and the rollback below uses that tag. To
   keep a copy off the Docker data root as well:

   ```sh
   docker save ghcr.io/stdevmac/payverge-backend:1.0.0 \
     ghcr.io/stdevmac/payverge-frontend:1.0.0 | gzip > ~/payverge-pre-release-images.tar.gz
   ```
2. Fetch the installer of the new release instead of running the
   `install.sh` already in the directory. An older copy has no PostgreSQL 18
   guard and would start the new release on the wrong data:

   ```sh
   cd /opt/payverge                 # the install directory
   curl -fsSLO https://github.com/stdevMac/payverge/releases/latest/download/install.sh
   bash install.sh --version 1.0.0
   ```

**Wrong-order errors.** The backend names both majors when they disagree:

- `postgres major version 15 does not match the genesis baseline's 18`: a
  1.0.0 backend reached PostgreSQL 15 data. On an installer install, run
  `./upgrade-postgres.sh` (below); on a managed database, upgrade the
  database to 18 with the provider's tool. Nothing was changed.
- `postgres major version 18 does not match the genesis baseline's 15`: a
  backend from before 1.0.0 reached PostgreSQL 18 data. This happens when
  `PAYVERGE_VERSION` alone is set back after the upgrade, or when a managed
  database was upgraded before the new release was deployed. Deploy 1.0.0,
  or roll back completely (old deploy files and PostgreSQL 15 data, see
  [Rolling back to PostgreSQL 15](#rolling-back-to-postgresql-15)).

PostgreSQL 18 also keeps its data in a different place: the `pgdata` volume,
mounted at `/var/lib/postgresql` (the server's data directory is
`/var/lib/postgresql/18/docker`). Your PostgreSQL 15 data stays in the old
`db` volume, which the new release mounts read-only and never changes.

**What happens if you just upgrade.** `install.sh` takes its usual
pre-upgrade backup, puts the new release files in place, sees the
PostgreSQL 15 data and stops before starting anything, naming
`./upgrade-postgres.sh`. A plain `docker compose up -d` with the new files
does not create an empty database either: the postgres service
(`postgres/pg18-guard.sh`) logs what to do and waits, its healthcheck stays
red, and the backend never starts.

**Upgrading the data.** Outside service hours, in the install directory:

```sh
./upgrade-postgres.sh --dry-run   # what it will do; changes nothing
./upgrade-postgres.sh             # asks before stopping Payverge
```

It:

1. stops the stack (`docker compose down`; every volume is kept);
2. starts PostgreSQL 15 on the `db` volume, records the row count of every
   table in every database, and dumps the whole cluster with `pg_dumpall`
   (roles with their passwords, databases, owners and grants) into
   `backups/pg18-upgrade-<time>/`;
3. starts PostgreSQL 18 on a new `pgdata` volume, restores the dump, runs
   `ANALYZE`, and compares the row counts with step 2. Any difference, or
   any restore error other than the expected "role already exists" for the
   superuser, stops it: the new volume is removed and the stack is left
   stopped with the `db` volume as it was;
4. starts Payverge (`--no-start` skips this).

Expect a few minutes per GB of database. The dump needs free disk space
in `backups/` of roughly the size of the data, compressed. Custom edits to
`pg_hba.conf` or `postgresql.conf` inside the old volume are not carried
over; put settings in `docker-compose.override.yml` (`command: postgres -c
...`) instead.

## Rolling back to PostgreSQL 15

A rollback across the major version means going back to the data from
before the upgrade, exactly as [a normal rollback](upgrades.md#rolling-back) restores the
pre-upgrade backup. Here that data is still in place: the `db` volume holds
the PostgreSQL 15 cluster as `upgrade-postgres.sh` dumped it, and the new
release mounts it read-only. Put back the deploy files you kept, set
`PAYVERGE_VERSION` in `.env` to the tag the installer printed for the kept
images (for example `1.0.0-pg15`), and start them:

```sh
docker compose down
# restore the deploy files you copied before upgrading
docker compose up -d                   # PostgreSQL 15 on the db volume again
```

If the `db` volume is gone, start the old files and restore the pre-upgrade
backup set the installer named (`daily/<time>`, see [Rolling back](upgrades.md#rolling-back)).

Anything written on PostgreSQL 18 after the upgrade is lost: the rollback
runs on the `db` volume as it was when the upgrade dumped it. From then on
the `pgdata` copy is stale in turn, since it misses what is written on 15.
The upgrade records a checksum of the 15 cluster's `global/pg_control` in
`pgdata`, so once 15 has run again, the PostgreSQL 18 release refuses to
start on that copy (`install.sh` stops, and the postgres service logs why
and waits) instead of silently serving older data. Before trying the upgrade
again, remove the stale copy: `docker volume rm <project>_pgdata` (the
project is `payverge` unless `COMPOSE_PROJECT_NAME` says otherwise), then
run `./upgrade-postgres.sh`.

## After the upgrade

Once the instance has run well on PostgreSQL 18 for a while,
free the space the old data takes: `docker volume rm <project>_db`. Backup
sets taken on PostgreSQL 15 still restore into 18 (`pg_restore` reads older
dumps).

## Other setups

- *Coolify / Dokploy* (`deploy/platforms/coolify`): the volume keeps its name
  and moves to `/var/lib/postgresql`. PostgreSQL 18 refuses to start on the
  15 data at its root (nothing is overwritten). Dump with the version you run
  now first (`pg_dumpall`), then empty the volume, deploy, and restore the dump
  with `psql`.
- *Managed databases* (Render, Railway, your own server): upgrade the
  database to PostgreSQL 18 with the provider's tool, then deploy 1.0.0
  right away: between the two steps the old backend refuses to start
  (`postgres major version 18 does not match the genesis baseline's 15`). On Render, `postgresMajorVersion: "18"` in `render.yaml` only
  applies when the Blueprint creates the database; an existing database
  keeps its version until you upgrade it from the Render dashboard (or
  dump, create a new 18 database and restore). Until then the backend
  refuses to start (`postgres major version 15 does not match the genesis
  baseline's 18`).
- *Public demo* ([public-demo.md](public-demo.md)): before re-taking the
  snapshot on PostgreSQL 18, copy `demo/pristine/` aside (for example to
  `demo/pristine.pg15/`). A snapshot dumped by 18 cannot be read by
  PostgreSQL 15's `pg_restore`, so a rollback needs the old one.
- *Development* (root `docker-compose.yml`): the `postgres_data` volume moves
  to `/var/lib/postgresql`; a throwaway dev database is simplest to
  recreate.
