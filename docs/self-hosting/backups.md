# Backups and restore

The deploy stack backs itself up every night. This page explains what is in
a backup, what is not, and how to prove you can restore one. The command
reference is in [deploy/README.md](../../deploy/README.md#backups).

## What is covered

| Data | In the nightly set? | Notes |
|---|---|---|
| Database | yes, `db.dump` | Consistent `pg_dump` snapshot, taken while the app runs. |
| Uploads (local storage) | yes, `storage.tar.gz` | Menus, logos, photos, documents. |
| Bundled MinIO | yes, `minio.tar.gz` | Only with the `minio` profile. |
| An external S3 bucket | **no** | Use the provider's versioning or replication ([storage.md](storage.md)). |
| `.env` | **no** | Keep it in your password manager. Without `PLUGIN_SECRET_KEY` a restored database cannot decrypt payment credentials. |
| Caddy certificates | no | Caddy gets new ones on a new server. |
| `rclone/rclone.conf` | no | Keep it with `.env`. |

Sets land in `./backups` (`BACKUP_DIR`) at `BACKUP_TIME` (03:30 UTC by
default), with 7 daily, 4 weekly and 6 monthly sets kept. If the server was off
at that time, the set is taken when it starts again. To keep a set longer,
rename its directory (`daily/before-menu-change`): it is then never deleted
for you, and `restore latest` skips it; restore it by its name. The variables are
in [configuration.md](configuration.md#deploy-stack-only).

## The three rules

1. **Copy sets off the server.** A backup on the same disk dies with it. Turn
   on the `backup-offsite` profile
   ([deploy/README.md](../../deploy/README.md#off-site-copies)).
2. **Watch it.** `docker compose logs backup` shows each run; a failed run
   exits non-zero and writes `archives_failed=` in the set's `MANIFEST`. Check
   that `ls backups/daily` gains a set every day, or alert on the newest
   set's age from your monitoring.
3. **Restore one.** Until you have restored a set, you do not know that your
   backups work. Do the drill below after installing and after any change to
   storage.

## Restore drill

This restores the newest set into a separate, throwaway Compose project on
any machine with Docker. Copy the newest set and your `.env` there first. The
drill's own `.env` then gets the lines below: `docker-compose.drill.yml` cuts
the copy off from the internet, so it cannot email a guest or reach a payment
provider, and turns its backup jobs off. Do not skip them. A restored database
still has pending bookings and reminders, and a normal start would act on them.

```sh
mkdir drill && cd drill
cp -RL /opt/payverge/. .            # or unpack the same release's deploy files and add your .env
mkdir -p backups/daily && cp -R /path/to/copied/set backups/daily/
cat >>.env <<'EOF'

# Restore drill: these lines win over the ones above.
COMPOSE_PROJECT_NAME=payverge-drill
COMPOSE_FILE=docker-compose.yml:docker-compose.drill.yml
COMPOSE_PROFILES=
BACKUP_DIR=./backups
HTTP_PORT=127.0.0.1:18080
HTTPS_PORT=127.0.0.1:18443
DRILL_PUBLIC_URL=https://localhost:18443
EDGE_SUBNET=172.30.1.0/24
EOF
docker compose -p payverge-drill up -d --wait postgres
docker compose -p payverge-drill --profile restore run --rm restore latest --yes
docker compose -p payverge-drill exec -T postgres \
  sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c "SELECT count(*) FROM businesses;"'
docker compose -p payverge-drill --profile '*' down -v    # delete the drill
```

The count should match production on the day of the set. To click through
the restored data, before the last command also run
`docker compose -p payverge-drill up -d`, open `https://localhost:18443` (accept
the certificate warning) and sign in with your email and password. Google
sign-in, AI, card payments and USDC do not work there, on purpose.

- Never start a copy of the database with the plain `docker-compose.yml`. If
  Compose says `docker-compose.drill.yml` is missing, the deploy files are from
  an older release: take that file from a newer one, do not go on without it.
- Keep `PLUGIN_SECRET_KEY` and the other secrets in the drill's `.env` as they
  are, or the restored credentials cannot be read.
- `EDGE_SUBNET` differs because the live stack holds the default one.
- If port 18080 or 18443 is taken, change it. `DRILL_PUBLIC_URL` must have the
  same port as `HTTPS_PORT` and be the address you open, or sign-in answers
  `untrusted request origin`.
- If your live `.env` sets `COMPOSE_FILE`, or you use a
  `docker-compose.override.yml`, list those files too, with
  `docker-compose.drill.yml` last.
- Photos in an external S3 bucket do not show. With the bundled MinIO, set
  `COMPOSE_PROFILES=minio` and `DRILL_STORAGE_DRIVER=s3` in the drill's `.env`.

What `restore` does: it verifies `SHA256SUMS` and refuses to run while
anything else is connected to the database. It then runs `pg_restore` into a
temporary database (`<database>_restore`) and unpacks the uploads (and MinIO
data) into a staging directory inside each volume. Only when all of that
succeeded does it rename the restored database into place and swap the volume
contents, so a failure before the swap leaves the live data unchanged. If
swapping a volume fails after the rename, the previous database is kept as
`<database>_pre_restore`, but that volume may be incomplete: fix the cause and
follow the error message to restore the set again. `--skip-storage` restores
only the database. The backend must be the version in the set's
`MANIFEST`, or newer.

### Evidence for this page

- **Run:** `scripts/ci/deploy-backup_test.sh`, the CI test of
  `deploy/backup/backup.sh` and `restore.sh`, against a throwaway PostgreSQL
  server on 127.0.0.1. It takes a set (database, uploads, MinIO data), checks
  the `MANIFEST`, checksums and weekly/monthly promotion, restores it, and
  compares the database and both volumes with the originals. It also checks
  that restore refuses a set with bad checksums and refuses while another
  client is connected. It ended with `all checks passed (PostgreSQL 14.22)`.
- **Run:** `scripts/ci/deploy_drill_contract.test.mjs`, which adds the drill lines
  above to a live `.env` and checks the resulting Compose configuration: no route
  out, no mail, no provider key, no backup job, its own project.
- **Not run:** the full Compose drill (backup service, `restore` service and
  the real `postgres:18` image in containers). Run the drill above on your own
  install before you rely on its backups.

## Rolling back an upgrade

A restore is also how you roll back a release: see
[upgrades.md](upgrades.md#rolling-back).

## Moving to a new server

See [deploy/README.md](../../deploy/README.md#moving-to-a-new-server). Stop the
old server's backend and frontend first and take a fresh set: anything written
after the set you copy does not move, and two running servers would both email
your guests. Then install the same version with `--no-start` on the new one, put
your saved `.env` in place, copy the set, restore, start and point DNS at it.
