#!/usr/bin/env bash
# Busy night test: one restaurant on a small server (2 CPUs, 4 GB), 40 tables,
# 120 guest phones on one address and 6 staff dashboards, with a restart of the
# backend in the middle and a rush at the end.
#
#   scripts/acceptance/busy-night.sh             # build, boot, play, tear down
#   scripts/acceptance/busy-night.sh --keep      # leave the stack running
#   scripts/acceptance/busy-night.sh --no-build  # reuse payverge-*:oss-accept
#
# See scripts/acceptance/README.md for the pace, the limits and what fails it.
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
HERE="$ROOT/scripts/acceptance"

KEEP=0
NO_BUILD=0
PROJECT="${BUSY_PROJECT:-busy-night-$$}"
HTTP_PORT="${BUSY_HTTP_PORT:-28082}"
HTTPS_PORT="${BUSY_HTTPS_PORT:-28445}"
READY_TIMEOUT="${BUSY_READY_TIMEOUT:-600}"
# Memory: the backend may end the night at most this much above where it was
# half a minute after its restart, and never above MEMORY_PEAK_MB (its limit is
# 1500 MB).
MEMORY_GROWTH_MB="${BUSY_MEMORY_GROWTH_MB:-300}"
MEMORY_PEAK_MB="${BUSY_MEMORY_PEAK_MB:-1200}"

usage() {
  sed -n '2,11p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
  cat <<'USAGE'
Options:
  --keep          do not tear the stack down at the end
  --no-build      reuse existing payverge-*:oss-accept images
Environment (defaults): BUSY_PHONES (120), BUSY_TABLES (40), BUSY_STAFF (6),
BUSY_EVENING_SECONDS (300), BUSY_RUSH_SECONDS (60), BUSY_RUSH_ORDERS (45),
BUSY_QUIET_SECONDS (60), BUSY_ORDER_P95_MS (1500), BUSY_MENU_P95_MS (1000),
BUSY_MEMORY_GROWTH_MB (300), BUSY_MEMORY_PEAK_MB (1200), BUSY_HTTP_PORT (28082),
BUSY_HTTPS_PORT (28445), BUSY_EDGE_SUBNET (172.30.252.0/24), BUSY_PROJECT.
USAGE
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --keep) KEEP=1 ;;
    --no-build) NO_BUILD=1 ;;
    -h | --help) usage; exit 0 ;;
    *) echo "unknown option: $1" >&2; usage >&2; exit 2 ;;
  esac
  shift
done

for tool in curl docker node openssl; do
  command -v "$tool" >/dev/null || { echo "FAIL: $tool is required" >&2; exit 2; }
done
docker compose version >/dev/null 2>&1 || { echo "FAIL: the docker compose plugin is required" >&2; exit 2; }

WORK="$(mktemp -d "${TMPDIR:-/tmp}/payverge-busy-night.XXXXXX")"
BASE="https://localhost:$HTTPS_PORT"
STEP="setup"
LOAD_PID=""

log() { printf '[%s] %s\n' "$(date -u +%H:%M:%S)" "$*"; }
step() { STEP="$1"; log "== $1"; }
fail() {
  printf '\nFAIL [%s]: %s\n' "$STEP" "$*" >&2
  exit 1
}

# Only what the Docker client needs (see zero-accounts.sh).
compose_env=(env -i "PATH=$PATH" "HOME=$HOME")
for var in DOCKER_HOST DOCKER_CONTEXT DOCKER_CONFIG DOCKER_CERT_PATH DOCKER_TLS_VERIFY \
  DOCKER_BUILDKIT BUILDX_BUILDER TMPDIR XDG_RUNTIME_DIR; do
  [[ -z "${!var:-}" ]] || compose_env+=("$var=${!var}")
done
files=(-f "$ROOT/deploy/docker-compose.yml" -f "$ROOT/deploy/docker-compose.build.yml"
  -f "$HERE/compose.acceptance.yml" -f "$HERE/compose.busy-night.yml")
compose() {
  "${compose_env[@]}" docker compose -p "$PROJECT" --env-file "$WORK/.env" "${files[@]}" "$@"
}

# hide_secrets: copy stdin without the generated passwords, tokens and keys.
hide_secrets() {
  local text value
  text="$(cat)"
  while IFS= read -r value; do
    [[ -z "$value" ]] || text="${text//"$value"/[hidden]}"
  done < <(sed -n -E 's/^(ADMIN_PASSWORD|DB_PASSWORD|JWT_SECRET_KEY|PLUGIN_SECRET_KEY)=//p' "$WORK/.env")
  printf '%s\n' "$text" | sed -E \
    -e 's/eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+/[hidden]/g' \
    -e 's/(token|password)(=|":")[^"& ]+/\1\2[hidden]/g'
}

cleanup() {
  local rc=$?
  trap - EXIT
  set +e
  if [[ -n "$LOAD_PID" ]]; then
    kill "$LOAD_PID" 2>/dev/null
    wait "$LOAD_PID" 2>/dev/null
  fi
  if [[ -f "$WORK/.env" ]]; then
    if [[ $rc -ne 0 ]]; then
      log "containers:"
      compose ps -a
      for svc in backend postgres caddy; do
        log "last lines of the $svc log (secrets removed):"
        compose logs --no-color --tail 80 "$svc" 2>&1 | hide_secrets
      done
    fi
    if [[ $KEEP -eq 1 ]]; then
      log "--keep: the stack is on $BASE, its settings in $WORK/.env. Remove it with:"
      log "  docker compose -p $PROJECT --env-file $WORK/.env ${files[*]} down -v && rm -rf $WORK"
      exit "$rc"
    fi
    log "tearing down compose project $PROJECT"
    compose down -v --remove-orphans >/dev/null 2>&1
  fi
  rm -rf "$WORK"
  [[ $rc -ne 0 ]] || log "PASS: busy night"
  exit "$rc"
}
trap cleanup EXIT

ready() {
  [[ "$(curl -sk --max-time 5 -o /dev/null -w '%{http_code}' "$BASE/api/v1/health/ready" 2>/dev/null || true)" == 200 ]]
}

# backend_mb: memory of the backend in MB, without the file cache.
backend_mb() {
  docker stats --no-stream --format '{{.MemUsage}}' "$BACKEND" 2>/dev/null | awk '{
    n = $1; unit = $1; sub(/[A-Za-z]+$/, "", n); sub(/^[0-9.]+/, "", unit)
    if (unit == "GiB") n *= 1024; else if (unit == "KiB") n /= 1024; else if (unit == "B") n = 0
    printf "%d\n", n }'
}
median() { sort -n | awk '{ v[NR] = $1 } END { if (NR) print v[int((NR + 1) / 2)]; else print 0 }'; }

sql() {
  # shellcheck disable=SC2016 # expanded inside the container
  compose exec -T postgres sh -c 'psql -X -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -At' <<<"$1"
}

# ---- boot ----------------------------------------------------------------------
step "start the stack on 2 CPUs and 4 GB"
ADMIN_EMAIL="admin@acceptance.test"
ADMIN_PASSWORD="$(openssl rand -hex 16)"
(
  umask 077
  cat >"$WORK/.env" <<SETTINGS
DOMAIN=localhost
PUBLIC_URL=$BASE
HTTP_PORT=$HTTP_PORT
HTTPS_PORT=$HTTPS_PORT
ADMIN_EMAIL=$ADMIN_EMAIL
ADMIN_PASSWORD=$ADMIN_PASSWORD
DB_PASSWORD=$(openssl rand -hex 24)
JWT_SECRET_KEY=$(openssl rand -hex 32)
PLUGIN_SECRET_KEY=$(openssl rand -hex 32)
PAYVERGE_VERSION=oss-accept
COMPOSE_PROFILES=
EMAIL_PROVIDER=log
EDGE_SUBNET=${BUSY_EDGE_SUBNET:-172.30.252.0/24}
SETTINGS
)
if [[ $NO_BUILD -eq 0 ]]; then
  log "building the images (backend, then frontend)"
  compose build --quiet backend
  compose build --quiet frontend
fi
compose up -d --no-build
deadline=$((SECONDS + READY_TIMEOUT))
until ready; do
  ((SECONDS < deadline)) || fail "/api/v1/health/ready did not return 200 within ${READY_TIMEOUT}s"
  sleep 3
done
# The phones check the certificate against the CA that Caddy made for localhost.
compose cp caddy:/data/caddy/pki/authorities/local/root.crt "$WORK/caddy-root.crt" >/dev/null ||
  fail "the certificate authority of Caddy could not be read"
curl -fsS --cacert "$WORK/caddy-root.crt" --max-time 10 -o /dev/null "$BASE/api/v1/health/ready" ||
  fail "the certificate of $BASE is not signed by the certificate authority of its Caddy"
total=0
for svc in postgres backend frontend caddy; do
  id="$(compose ps -q "$svc")"
  limits="$(docker inspect -f '{{.HostConfig.CpusetCpus}} {{.HostConfig.Memory}}' "$id")"
  [[ "${limits%% *}" == "0,1" && "${limits##* }" -gt 0 ]] || fail "$svc has no CPU or memory limit: $limits"
  total=$((total + ${limits##* }))
done
((total <= 4096 * 1024 * 1024)) || fail "the memory limits add up to $((total / 1024 / 1024)) MB, more than 4096"
log "all containers share CPUs 0 and 1; memory limits add up to $((total / 1024 / 1024)) MB"
BACKEND="$(compose ps -q backend)"

# ---- the night -------------------------------------------------------------------
step "a busy night"
pin=()
if command -v taskset >/dev/null && (($(nproc) >= 4)); then
  # The phones must not take time from the two CPUs of the server.
  pin=(taskset -c "2,3")
  log "the phones run on CPUs 2 and 3"
else
  log "warning: the phones share CPUs with the server; times will be higher than real"
fi
BUSY_WORK="$WORK" BUSY_BASE="$BASE" BUSY_ADMIN_EMAIL="$ADMIN_EMAIL" BUSY_ADMIN_PASSWORD="$ADMIN_PASSWORD" \
  ${pin[@]+"${pin[@]}"} node "$HERE/busy-night-load.mjs" run &
LOAD_PID=$!

phase=before
restarted=0
next=0
: >"$WORK/memory"
while kill -0 "$LOAD_PID" 2>/dev/null; do
  if [[ $phase == before && -f "$WORK/restart-please" ]]; then
    compose restart backend >/dev/null 2>&1 || fail "docker compose restart backend failed"
    : >"$WORK/restart-done"
    phase=after
    restarted=$SECONDS
  fi
  if [[ $phase == after && -f "$WORK/quiet" ]]; then phase=quiet; fi
  if ((SECONDS >= next)); then
    next=$((SECONDS + 10))
    mb="$(backend_mb || true)"
    if [[ -n "$mb" && "$mb" -gt 0 ]]; then
      label=$phase
      # The first half minute after a start is warm-up.
      [[ $phase != after ]] || ((SECONDS - restarted >= 30)) || label=warmup
      echo "$label $mb" >>"$WORK/memory"
    fi
  fi
  sleep 0.5
done
load_status=0
wait "$LOAD_PID" || load_status=$?
LOAD_PID=""
bad=0
((load_status == 0)) || bad=1

# ---- what is left behind -------------------------------------------------------------
step "orders and bills in the database"
if [[ -s "$WORK/results.json" ]]; then
  sql "select coalesce(client_request_id, ''), id, bill_id, status from orders order by id" >"$WORK/orders.txt"
  sql "select b.id, b.subtotal, b.tax_amount, b.service_fee_amount, b.total_amount, b.paid_amount,
    coalesce((select sum(round(i.subtotal * 100)) from bill_items i where i.bill_id = b.id), 0)::bigint
    from bills b order by b.id" >"$WORK/bills.txt"
  BUSY_WORK="$WORK" node "$HERE/busy-night-load.mjs" verify || bad=1
else
  echo "FAIL: the night did not reach its end, so the orders were not compared" >&2
  bad=1
fi

step "memory of the backend"
of() { awk -v p="$1" '$1 == p { print $2 }' "$WORK/memory"; }
early="$(of after | head -n 6 | median)"
late="$(of quiet | tail -n 4 | median)"
peak="$(awk '$2 > m { m = $2 } END { print m + 0 }' "$WORK/memory")"
log "before the restart $(of before | median) MB, one minute after it $early MB, at the end $late MB, peak $peak MB"
if ((early == 0 || late == 0)); then
  echo "FAIL: too few memory readings" >&2
  bad=1
elif ((late - early > MEMORY_GROWTH_MB)); then
  echo "FAIL: the backend grew by $((late - early)) MB after its restart, the limit is $MEMORY_GROWTH_MB" >&2
  bad=1
fi
if ((peak > MEMORY_PEAK_MB)); then
  echo "FAIL: the backend used $peak MB, the limit is $MEMORY_PEAK_MB" >&2
  bad=1
fi
for svc in postgres backend frontend caddy; do
  state="$(docker inspect -f '{{.State.Status}} {{.State.OOMKilled}} {{.RestartCount}}' "$(compose ps -aq "$svc")")"
  if [[ "$state" != "running false 0" ]]; then
    echo "FAIL: $svc crashed or ran out of memory (status, out of memory, restarts: $state)" >&2
    bad=1
  fi
done
panics="$(compose logs --no-color backend 2>/dev/null | grep -c 'panic recovered\|^panic:' || true)"
if ((panics > 0)); then
  echo "FAIL: the backend log has $panics panics" >&2
  bad=1
fi

STEP="busy night"
((bad == 0)) || fail "see the FAIL lines above"
