#!/usr/bin/env bash
# Upgrade and rollback test: a restaurant that runs a published release goes to
# the version of this checkout, back again by restoring the backup from before
# the upgrade, and up again.
#
#   scripts/acceptance/upgrade-rollback.sh             # build, run, tear down
#   scripts/acceptance/upgrade-rollback.sh --keep      # leave the stack running
#   scripts/acceptance/upgrade-rollback.sh --no-build  # reuse the images of an
#                                                      # earlier run
#
# See scripts/acceptance/README.md for what each step proves.
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"

KEEP=0
NO_BUILD=0
FROM="${UPGRADE_FROM_VERSION:-1.3.1}"
# Never published, so the pull that install.sh tries finds nothing and it goes
# on with the images built here, as it does on a server without a connection.
TO="${UPGRADE_TO_VERSION:-99.0.0-acceptance}"
PROJECT="${UPGRADE_PROJECT:-upgrade-acceptance-$$}"
HTTP_PORT="${UPGRADE_HTTP_PORT:-28081}"
HTTPS_PORT="${UPGRADE_HTTPS_PORT:-28444}"
SUBNET="${UPGRADE_EDGE_SUBNET:-172.30.253.0/24}"
RELEASES="${UPGRADE_RELEASES_URL:-https://github.com/stdevMac/payverge/releases}"
IMAGES="ghcr.io/stdevmac/payverge"

usage() {
  sed -n '2,11p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
  cat <<'EOF'
Options:
  --keep          do not tear the stack down at the end
  --no-build      reuse the images that an earlier run built and tagged
Environment: UPGRADE_FROM_VERSION (1.3.1; 1.2.0 works too),
UPGRADE_HTTP_PORT (28081), UPGRADE_HTTPS_PORT (28444),
UPGRADE_EDGE_SUBNET (172.30.253.0/24),
UPGRADE_PROJECT (upgrade-acceptance-<pid>), UPGRADE_RELEASES_URL.
EOF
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

for tool in curl docker git jq openssl python3 tar; do
  command -v "$tool" >/dev/null || { echo "FAIL: $tool is required" >&2; exit 2; }
done
docker compose version >/dev/null 2>&1 || { echo "FAIL: the docker compose plugin is required" >&2; exit 2; }

WORK="$(mktemp -d "${TMPDIR:-/tmp}/payverge-upgrade.XXXXXX")"
DIR="$WORK/payverge"
BASE="https://localhost:$HTTPS_PORT"
API="$BASE/api/v1"
STEP="setup"
MIRROR_PID=""
# The newest migration of this checkout: where the upgrade must end.
SCHEMA_TO="$(find "$ROOT/backend/migrations" -name '*.up.sql' | sed 's|.*/0*\([0-9]*\)_.*|\1|' | sort -n | tail -n 1)"
SCHEMA_FROM="" # read from the database of the published release
SECRETS=()

log() { printf '[%s] %s\n' "$(date -u +%H:%M:%S)" "$*"; }
step() { STEP="$1"; log "== $1"; }

# redact: copy stdin to stdout without the values this run must not print.
redact() {
  local text secret
  text="$(cat)"
  for secret in ${SECRETS[@]+"${SECRETS[@]}"}; do
    [[ -z "$secret" ]] || text="${text//"$secret"/[hidden]}"
  done
  printf '%s\n' "$text" | sed -E \
    -e 's/eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+/[hidden]/g' \
    -e 's/(token|staff_sign_in|password)(=|":")[^"& ]+/\1\2[hidden]/g'
}
body() { head -c 600 "$WORK/body" 2>/dev/null | redact; }
fail() {
  printf '\nFAIL [%s]: %s\n' "$STEP" "$(printf '%s' "$*" | redact)" >&2
  exit 1
}

# ---- Docker and the installer --------------------------------------------------
# Only what the Docker client needs: a variable exported in this shell would win
# over the .env of the installation (see zero-accounts.sh).
clean_env=(env -i "PATH=$PATH" "HOME=$HOME")
for var in DOCKER_HOST DOCKER_CONTEXT DOCKER_CONFIG DOCKER_CERT_PATH DOCKER_TLS_VERIFY \
  DOCKER_BUILDKIT BUILDX_BUILDER TMPDIR XDG_RUNTIME_DIR; do
  [[ -z "${!var:-}" ]] || clean_env+=("$var=${!var}")
done
compose() { (cd "$DIR" && "${clean_env[@]}" docker compose "$@"); }

# run_installer [VAR=value...] -- SCRIPT ARGS...: run an install.sh the way an
# owner does, and show its output without the admin password.
run_installer() {
  local extra=() status=0 from="$WORK"
  while [[ "$1" != -- ]]; do extra+=("$1"); shift; done
  shift
  [[ ! -d "$DIR" ]] || from="$DIR"
  (cd "$from" && "${clean_env[@]}" ${extra[@]+"${extra[@]}"} bash "$@") \
    >"$WORK/install.log" 2>&1 </dev/null || status=$?
  redact <"$WORK/install.log" | sed 's/^/    | /'
  return "$status"
}
installer() { # installer LABEL [VAR=value...] -- SCRIPT ARGS...: it must succeed
  local label="$1" status=0
  shift
  run_installer "$@" || status=$?
  ((status == 0)) || fail "$label: install.sh exited with $status"
}

env_value() { sed -n "s/^$1=//p" "$DIR/.env" | tail -n 1; }
set_version() { # set_version VERSION: edit .env by hand, as the owner does
  sed "s/^PAYVERGE_VERSION=.*/PAYVERGE_VERSION=$1/" "$DIR/.env" >"$WORK/env.new"
  cat "$WORK/env.new" >"$DIR/.env" # keeps the mode of the file
  rm -f "$WORK/env.new"
}

services_healthy() { # services_healthy VERSION
  local deadline=$((SECONDS + 240)) rows bad svc
  while :; do
    rows="$(docker ps -a --filter "label=com.docker.compose.project=$PROJECT" \
      --filter "label=com.docker.compose.oneoff=False" \
      --format '{{.Label "com.docker.compose.service"}}|{{.Image}}|{{.Status}}')"
    bad=""
    for svc in postgres backend frontend caddy backup; do
      grep -Eq "^$svc\|[^|]*\|Up " <<<"$rows" || bad="$bad $svc(not running)"
    done
    for svc in postgres backend frontend; do
      grep -Eq "^$svc\|.*\(healthy\)" <<<"$rows" || bad="$bad $svc(not healthy)"
    done
    ! grep -Eq '\(unhealthy\)|Restarting' <<<"$rows" || bad="$bad unhealthy-or-restarting"
    for svc in backend frontend; do
      grep -q "^$svc|$IMAGES-$svc:$1|" <<<"$rows" || bad="$bad $svc(not version $1)"
    done
    [[ -n "$bad" ]] || break
    ((SECONDS < deadline)) || fail "containers after 240 s:$bad"$'\n'"$rows"
    sleep 4
  done
  [[ "$(env_value PAYVERGE_VERSION)" == "$1" ]] || fail ".env does not name version $1"
  log "postgres, backend, frontend, caddy and backup run, version $1"
}

sql() {
  # shellcheck disable=SC2016 # expanded inside the container
  compose exec -T postgres sh -c 'psql -X -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -At' <<<"$1"
}

# schema_is VERSION: the database is at this migration, which finished.
schema_is() {
  local got
  got="$(sql "select version, dirty from schema_migrations")"
  [[ "$got" == "$1|f" ]] || fail "the database should be at migration $1, finished; it says \"$got\""
  log "the database is at migration $1"
}

# The configured key must reach the server, or "starts with AI" proves nothing.
ai_configured() {
  local id
  id="$(compose ps -q backend)"
  docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$id" | grep -c '^OPENROUTER_API_KEY=.' >/dev/null ||
    fail "the backend container has no OPENROUTER_API_KEY"
  as guest GET /instance 200
  expect '.features.ai==true' "the server should report AI as configured"
}

cleanup() {
  local rc=$?
  trap - EXIT
  set +e
  if [[ -n "$MIRROR_PID" ]]; then
    kill "$MIRROR_PID" 2>/dev/null
    wait "$MIRROR_PID" 2>/dev/null
  fi
  if [[ $rc -ne 0 && -f "$DIR/docker-compose.yml" ]]; then
    log "containers:"
    compose ps -a 2>&1 | redact
    for svc in backend postgres caddy frontend; do
      log "last lines of the $svc log (secrets removed):"
      compose logs --no-color --tail 60 "$svc" 2>&1 | redact
    done
  fi
  if [[ $KEEP -eq 1 && -f "$DIR/docker-compose.yml" ]]; then
    log "--keep: the installation is in $DIR ($BASE). Remove it with:"
    log "  (cd $DIR && docker compose down -v --remove-orphans) && rm -rf $WORK"
  else
    if [[ -f "$DIR/docker-compose.yml" ]]; then
      log "tearing down compose project $PROJECT"
      compose down -v --remove-orphans >/dev/null 2>&1
    fi
    rm -rf "$WORK"
  fi
  [[ $rc -ne 0 ]] || log "PASS: upgrade $FROM -> this checkout -> $FROM from the backup -> this checkout"
  exit "$rc"
}
trap cleanup EXIT

# ---- API helpers ---------------------------------------------------------------
# Each person has a cookie jar, as a browser has: owner, owner2 (the owner's
# other device), manager, server. "guest" has none.
# as WHO METHOD PATH STATUS_REGEX [curl args]; the reply lands in $WORK/body.
as() {
  local who="$1" method="$2" path="$3" want="$4" code
  shift 4
  code="$(call "$who" "$method" "$path" "$@")" || fail "$who $method $path: no answer"
  # The access cookie lasts 15 minutes; a browser renews it on a 401.
  if [[ "$code" == 401 && "$who" != guest && ! 401 =~ ^($want)$ ]]; then
    [[ "$(call "$who" POST /auth/refresh)" == 200 ]] || fail "$who: the session cannot be renewed: $(body)"
    code="$(call "$who" "$method" "$path" "$@")" || fail "$who $method $path: no answer"
  fi
  [[ "$code" =~ ^($want)$ ]] || fail "$who $method $path: HTTP $code, want $want: $(body)"
}
call() {
  local who="$1" method="$2" path="$3" jar=()
  shift 3
  [[ "$who" == guest ]] || jar=(-b "$WORK/$who.jar" -c "$WORK/$who.jar")
  curl -sSk --max-time 60 -o "$WORK/body" -w '%{http_code}' -X "$method" \
    -H "Origin: $BASE" ${jar[@]+"${jar[@]}"} "$@" "$API$path"
}
JSON=(-H 'Content-Type: application/json' --data-binary)
json() { jq -r "$1" "$WORK/body"; }
expect() { # expect JQ_FILTER DESCRIPTION: the filter must print true
  [[ "$(jq -r "$1" "$WORK/body" 2>/dev/null)" == true ]] || fail "$2: $(body)"
}

login() { # login WHO PASSWORD
  rm -f "$WORK/$1.jar"
  as "$1" POST /auth/login 200 "${JSON[@]}" \
    "$(jq -n --arg e "$ADMIN_EMAIL" --arg p "$2" '{email:$e,password:$p}')"
}

# same_session WHO: the cookies from before still sign this person in. No
# renewal first, then a renewal, because a browser needs both.
same_session() {
  [[ "$(call "$1" GET /auth/session-info)" == 200 ]] || fail "$1: session-info: $(body)"
  expect '.authenticated==true' "the $1 was signed out"
  [[ "$(call "$1" POST /auth/refresh)" == 200 ]] || fail "$1: the session cannot be renewed: $(body)"
  as "$1" GET "/inside/businesses/$BIZ/orders" 200
}

# guest_order TABLE_CODE ITEMS_JSON KEY: sets ORDER, BILL and TOKEN.
guest_order() {
  as guest POST "/guest/table/$1/order" 201 -H "X-Request-Id: $PROJECT-$3" "${JSON[@]}" \
    "$(jq -n --argjson items "$2" '{items:$items}')"
  ORDER="$(json .order.id)"
  BILL="$(json .bill.id)"
  TOKEN="$(json .bill.public_token)"
  SECRETS+=("$TOKEN")
}
dish() { # dish steak|soup QUANTITY
  case "$1" in
    steak) jq -nc --arg id "$STEAK" --argjson q "$2" '{menu_item_name:"Steak",menu_item_id:$id,quantity:$q,price:12}' ;;
    soup) jq -nc --arg id "$SOUP" --argjson q "$2" '{menu_item_name:"Soup",menu_item_id:$id,quantity:$q,price:5}' ;;
  esac
}
status() { # status WHO ORDER_ID STATUS...: move an order step by step
  local who="$1" id="$2" next
  shift 2
  for next in "$@"; do
    as "$who" PUT "/inside/businesses/$BIZ/orders/$id/status" 200 "${JSON[@]}" "{\"status\":\"$next\"}"
  done
}
pay() { # pay WHO BILL_ID AMOUNT KEY
  as "$1" POST "/inside/bills/$2/alternative-payment" '200|201' -H "Idempotency-Key: $PROJECT-$4" "${JSON[@]}" \
    "{\"amount\":\"$3\",\"payment_method\":\"cash\",\"business_confirmation\":true}"
}
bill_is() { # bill_is BILL_ID TOTAL PAID STATUS_REGEX
  as owner GET "/inside/bills/$1" 200
  expect ".bill | .total_amount==$2 and .paid_amount==$3 and (.status|test(\"^($4)\$\"))" \
    "bill $1 should have total $2, paid $3, status $4"
}

# order_paid_on TABLE_CODE KEY: a guest orders, staff approve it, cash settles it.
order_paid_on() {
  guest_order "$1" "[$(dish steak 1)]" "$2"
  status server "$ORDER" approved
  bill_is "$BILL" 13.2 0 open
  pay server "$BILL" 13.20 "$2-pay"
  expect '.payment_breakdown.is_complete==true and .payment_breakdown.remaining==0' "13.20 should settle the new bill"
  bill_is "$BILL" 13.2 13.2 'paid|closed'
  BILLS+=("$BILL")
  ORDERS+=("$ORDER")
}

check_photo() {
  local code
  code="$(curl -sSk --max-time 30 -o "$WORK/photo.got" -w '%{http_code}' "$BASE$PHOTO")" || fail "GET $PHOTO failed"
  [[ "$code" == 200 ]] || fail "GET $PHOTO: HTTP $code"
  cmp -s "$WORK/photo.png" "$WORK/photo.got" || fail "the menu photo has other bytes"
}

# pages: addresses that guests and staff kept (printed codes, bookmarks, links in
# mails) end on a page.
pages() {
  local page code
  for page in / /dashboard /staff/login "/b/$SLUG" "/t/$T1" "/t/$T1/menu" "/t/$T1/bill" "/t/$T4" \
    "/business/$BIZ/dashboard" "/business/$BIZ/dashboard?tab=bills" "/reservations/$RESERVATION_CODE" \
    "/staff/accept-invitation?token=$INVITE_TOKEN"; do
    code="$(curl -sSkL --max-time 60 -o "$WORK/page.html" -w '%{http_code}' "$BASE$page")" || fail "GET $page failed"
    [[ "$code" == 200 ]] || fail "GET $page: HTTP $code"
  done
  log "12 saved addresses answer 200"
}

# snapshot NAME: what the owner sees, through the API, plus counts and sums from
# the database. Only facts that no upgrade may change, so two files compare with
# diff. What this release changes on purpose is checked by intended_changes.
snapshot() {
  local out="$WORK/$1.snapshot" id
  : >"$out"
  for id in "${BILLS[@]}"; do
    as owner GET "/inside/bills/$id" 200
    jq -S '{bill:(.bill|{id,bill_number,table_id,status,subtotal,tax_amount,service_fee_amount,total_amount,
      paid_amount,remaining,tip_amount,public_token}),
      items:([.items[]|{id,name,quantity,price,subtotal,order_id}]|sort_by(.id)), history:.history_total}' "$WORK/body" >>"$out"
  done
  for id in "${ORDERS[@]}"; do
    as owner GET "/inside/businesses/$BIZ/orders/$id" 200
    jq -S '.order|{id,bill_id,order_number,status,created_by,notes,
      items:[.items[]|{menu_item_name,quantity,price}]}' "$WORK/body" >>"$out"
  done
  as owner GET "/inside/businesses/$BIZ/tables" 200
  jq -S '[.tables[]|{id,name,table_code,capacity}]|sort_by(.id)' "$WORK/body" >>"$out"
  as guest GET "/guest/table/$T1/menu" 200
  jq -S '[.categories[]|{name,items:[.items[]|{id,name,price,image}]}]' "$WORK/body" >>"$out"
  as owner GET "/inside/businesses/$BIZ/cash-register/current" 200
  expect '.session.status=="open"' "the cash drawer should be open"
  jq -S '.session|{id,status,opening_float,cash_sales,cash_refunds,cash_in,cash_out}' "$WORK/body" >>"$out"
  as owner GET "/inside/businesses/$BIZ/alerts/settings" 200
  jq -S '{enabled,sound_enabled,volume,repeat_interval_seconds,events:(.event_settings|{order_new,bill_new,payment_received})}' \
    "$WORK/body" >>"$out"
  as owner GET "/inside/businesses/$BIZ/alerts?recent=1" 200
  jq -S '[.alerts[]|{id,type}]|sort_by(.id)' "$WORK/body" >>"$out"
  as owner GET "/inside/businesses/$BIZ/reservations/$RESERVATION" 200
  jq -S '{id,status,customer_name,party_size,reservation_time,table_id,confirmation_code}' "$WORK/body" >>"$out"
  as owner GET "/inside/businesses/$BIZ/staff" 200
  jq -S '{staff:([.staff[]|{id,email,name,role,is_active}]|sort_by(.id)),
    invited:([.pending_invitations[]|{id,email,role,status}]|sort_by(.id))}' "$WORK/body" >>"$out"
  as owner GET "/inside/businesses/$BIZ/staff/$SERVER_ID/permissions" 200
  jq -S '.custom_grants|sort' "$WORK/body" >>"$out"
  {
    for id in users businesses menus tables bills bill_items orders alternative_payments bill_history_events staff \
      staff_invitations staff_notifications table_reservations cash_register_sessions business_alert_settings \
      inventory_items inventory_movements comp_void_audit; do
      printf "select '%s rows', count(*) from %s;\n" "$id" "$id"
    done
    echo "select 'bill cents', sum(subtotal), sum(tax_amount), sum(total_amount), sum(paid_amount) from bills;"
    echo "select 'payment cents', status, sum(amount) from alternative_payments group by status order by status;"
    echo "select 'tip cents', sum(tip_amount_cents) from alternative_payments;"
    # The reason of a void moved out of the order in migration 3 (intended_changes).
    echo "select 'cancel reason', id, cancel_reason from orders where status='cancelled' and id<>$VOID_ORDER order by id;"
    echo "select 'void reason', count(*) from bill_history_events where event_type='bill_item.voided' and reason='$VOID_REASON';"
    echo "select 'stock', id, name, current_quantity from inventory_items order by id;"
    echo "select 'stock moved', count(*), sum(quantity_delta) from inventory_movements;"
  } >"$WORK/facts.sql"
  sql "$(cat "$WORK/facts.sql")" >>"$out" || fail "the facts could not be read from the database"
}
same_as() { # same_as BEFORE AFTER
  if ! diff -u "$WORK/$1.snapshot" "$WORK/$2.snapshot" >"$WORK/diff"; then
    redact <"$WORK/diff" >&2
    fail "the data changed between \"$1\" and \"$2\" (see the difference above)"
  fi
  log "bills, payments, orders, menu, tables, drawer, stock, alerts, reservation, staff, permission and row counts are the same"
}

# lost_cent_is_noticed BEFORE: take one cent from a payment. The comparison must
# see it, or "the same" above proves nothing.
lost_cent_is_noticed() {
  local id
  id="$(sql "select max(id) from alternative_payments where bill_id=$PAID_BILL")"
  sql "update alternative_payments set amount=amount-1 where id=$id" >/dev/null
  snapshot one-cent-less
  sql "update alternative_payments set amount=amount+1 where id=$id" >/dev/null
  ! cmp -s "$WORK/$1.snapshot" "$WORK/one-cent-less.snapshot" || fail "the comparison does not notice a lost cent"
  [[ "$(diff "$WORK/$1.snapshot" "$WORK/one-cent-less.snapshot" | grep -c '^>')" == 1 ]] ||
    fail "one lost cent should change one fact"
  log "the comparison notices one lost cent"
}

# intended_changes: what migration 3 changes in the data of an older release
# (docs/self-hosting/upgrades.md), and nothing else of it.
intended_changes() {
  local count id number
  ((SCHEMA_FROM < 3 && SCHEMA_TO >= 3)) || return 0
  count="$(sql "select count(*) from bills")"
  [[ "$(sql "select string_agg(display_number::text, ',' order by created_at, id) from bills")" == "$(seq -s, 1 "$count" | sed 's/,$//')" ]] ||
    fail "the bills should be numbered 1 to $count in the order they were created"
  [[ "$(sql "select last_value from business_sequences where business_id=$BIZ and name='bill'")" == "$count" ]] ||
    fail "the next bill should get number $((count + 1))"
  number=0
  for id in "${BILLS[@]}"; do
    number=$((number + 1))
    as owner GET "/inside/bills/$id" 200
    expect ".bill.display_number==$number" "staff should read number $number on bill $id"
  done
  as guest GET "/guest/bill/$OPEN_TOKEN" 200
  expect '(.bill // .).display_number==1' "the guest should read the same number as staff"
  log "bills have the numbers 1 to $count, for staff and for the guest"
  [[ -z "$(sql "select cancel_reason from orders where id=$VOID_ORDER")" ]] ||
    fail "the reason of a void is still on the order, where the guest reads it"
  log "the reason of a void is only in the bill history"
  [[ "$(sql "select distinct movement_type from inventory_movements")" == opening ]] ||
    fail "the stock an item started with should be an opening movement"
  log "the stock an item started with is an opening movement"
}

# ---- 1. images and the stand-in release ------------------------------------------
if [[ $NO_BUILD -eq 0 ]]; then
  step "build the images of this checkout, tagged as version $TO"
  for image in backend frontend; do
    args=()
    while IFS= read -r line; do args+=(--build-arg "$line"); done \
      < <(cd "$ROOT" && bash scripts/ci/image-build-args.sh "$image" "$TO")
    [[ ${#args[@]} -gt 0 ]] || fail "no build arguments for $image"
    "${clean_env[@]}" docker build -q "${args[@]}" -t "$IMAGES-$image:$TO" "$ROOT/$image" >/dev/null
    log "built $image"
  done
else
  for image in backend frontend; do
    docker image inspect "$IMAGES-$image:$TO" >/dev/null 2>&1 || fail "--no-build: $IMAGES-$image:$TO does not exist"
  done
fi

step "a release page for version $TO on this machine"
# install.sh takes every release from PAYVERGE_RELEASES_URL over https. This one
# holds the deploy files of this checkout, packed like a real release
# (scripts/ci/release-assets.sh), so the whole of install.sh runs unchanged.
site="$WORK/site/download/v$TO"
bundle="payverge-deploy-$TO"
mkdir -p "$site" "$WORK/$bundle"
(cd "$ROOT" && git ls-files -z -- deploy LICENSE NOTICE) >"$WORK/files"
while IFS= read -r -d '' file; do
  [[ -f "$ROOT/$file" ]] || continue # deleted in this checkout, not yet committed
  mkdir -p "$WORK/$bundle/$(dirname "${file#deploy/}")"
  cp -p "$ROOT/$file" "$WORK/$bundle/${file#deploy/}"
done <"$WORK/files"
[[ -f "$WORK/$bundle/install.sh" && -f "$WORK/$bundle/docker-compose.yml" ]] || fail "the deploy files are not complete"
tar -czf "$site/$bundle.tar.gz" -C "$WORK" "$bundle"
(cd "$site" && openssl dgst -sha256 -r "$bundle.tar.gz" | sed 's/ \*/  /' >SHA256SUMS)
openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj /CN=localhost -addext subjectAltName=DNS:localhost \
  -keyout "$WORK/mirror.key" -out "$WORK/mirror.crt" 2>/dev/null
cat >"$WORK/mirror.py" <<'EOF'
import functools, http.server, ssl, sys
site, cert, key, port_file = sys.argv[1:]
handler = functools.partial(http.server.SimpleHTTPRequestHandler, directory=site)
server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), handler)
context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
context.load_cert_chain(cert, key)
server.socket = context.wrap_socket(server.socket, server_side=True)
with open(port_file, "w") as f:
    f.write(str(server.server_address[1]))
server.serve_forever()
EOF
python3 "$WORK/mirror.py" "$WORK/site" "$WORK/mirror.crt" "$WORK/mirror.key" "$WORK/mirror.port" >/dev/null 2>&1 &
MIRROR_PID=$!
for _ in 1 2 3 4 5 6 7 8 9 10; do [[ -s "$WORK/mirror.port" ]] && break; sleep 0.5; done
[[ -s "$WORK/mirror.port" ]] || fail "the release page did not start"
MIRROR="https://localhost:$(cat "$WORK/mirror.port")"
mirror_env=("PAYVERGE_RELEASES_URL=$MIRROR" "CURL_CA_BUNDLE=$WORK/mirror.crt")
curl -fsS --noproxy localhost --cacert "$WORK/mirror.crt" -o /dev/null "$MIRROR/download/v$TO/SHA256SUMS" ||
  fail "the release page does not answer"
if command -v cosign >/dev/null; then
  # With cosign present install.sh also wants the signature that only GitHub's
  # release workflow can make. Accept this page's, and only this page's.
  mkdir -p "$WORK/bin"
  printf '#!/bin/sh\nexit 0\n' >"$WORK/bin/cosign"
  chmod +x "$WORK/bin/cosign"
  echo '{}' >"$site/SHA256SUMS.sigstore.json"
  mirror_env+=("PATH=$WORK/bin:$PATH")
  log "cosign found: the signature of the stand-in release is not checked"
fi

# ---- 2. the published release --------------------------------------------------
step "install release $FROM with its own install.sh"
curl -fsSL --proto '=https' --retry 5 -o "$WORK/install-$FROM.sh" "$RELEASES/download/v$FROM/install.sh" ||
  fail "install.sh of $FROM could not be downloaded"
ADMIN_EMAIL="owner@acceptance.test"
FAKE_KEY="sk-or-v1-not-a-real-key-$(openssl rand -hex 8)"
installer "install $FROM" "COMPOSE_PROJECT_NAME=$PROJECT" -- "$WORK/install-$FROM.sh" --dir "$DIR" --domain localhost \
  --admin-email "$ADMIN_EMAIL" --version "$FROM" --http-port "127.0.0.1:$HTTP_PORT" \
  --https-port "127.0.0.1:$HTTPS_PORT" --yes --no-start
[[ "$(env_value COMPOSE_PROJECT_NAME)" == "$PROJECT" ]] || fail "install.sh did not keep the project name"
# The installer shows this password once and then takes it out of .env.
PASSWORD="$(env_value ADMIN_PASSWORD)"
[[ -n "$PASSWORD" ]] || fail "install.sh generated no admin password"
for name in ADMIN_PASSWORD DB_PASSWORD JWT_SECRET_KEY PLUGIN_SECRET_KEY MINIO_ROOT_PASSWORD; do
  SECRETS+=("$(env_value "$name")")
done
SECRETS+=("$FAKE_KEY")
printf '\n# Added by the acceptance test.\nOPENROUTER_API_KEY=%s\nEDGE_SUBNET=%s\n' "$FAKE_KEY" "$SUBNET" >>"$DIR/.env"
installer "start $FROM" -- install.sh
services_healthy "$FROM"

step "a week of a restaurant's data on $FROM"
ai_configured
login owner "$PASSWORD"
login owner2 "$PASSWORD"
SLUG="acceptance-grill"
as owner POST /inside/businesses '200|201' -H "Idempotency-Key: $PROJECT-venue" "${JSON[@]}" \
  "{\"name\":\"Acceptance Grill\",\"custom_url\":\"$SLUG\",\"business_page_enabled\":true,\"default_currency\":\"USD\",\"timezone\":\"UTC\",\"tax_rate\":10}"
BIZ="$(json .id)"
[[ "$BIZ" =~ ^[0-9]+$ ]] || fail "the venue has no id: $(body)"
as owner PUT "/inside/businesses/$BIZ/operating-hours" 200 "${JSON[@]}" \
  "$(jq -nc '[range(7)|{day_of_week:.,open_time:"00:00",close_time:"23:59",is_closed:false}]')"

printf '\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89\x00\x00\x00\rIDATx\x9cc\xf8\xcf\xc0\xf0\x1f\x00\x05\x00\x01\xff\x89\x99=\x1d\x00\x00\x00\x00IEND\xaeB`\x82' >"$WORK/photo.png"
as owner POST "/inside/businesses/$BIZ/uploads" '200|201' -F "file=@$WORK/photo.png;type=image/png" -F folder=menu
PHOTO="$(json .location)"
[[ "$PHOTO" == /media/* ]] || fail "the photo is not under /media: $PHOTO"
check_photo
as owner POST "/inside/businesses/$BIZ/menu/categories" '200|201' "${JSON[@]}" '{"name":"Mains"}'
CATEGORY="$(json .category.id)"
VERSION="$(json .version)"
add_dish() { # add_dish NAME PRICE: prints nothing, sets ITEM and VERSION
  as owner POST "/inside/businesses/$BIZ/menu/items" '200|201' "${JSON[@]}" \
    "$(jq -n --arg c "$CATEGORY" --argjson v "$VERSION" --arg n "$1" --argjson p "$2" --arg img "$PHOTO" \
      '{version:$v,category_id:$c,item:{name:$n,description:"",price:$p,is_available:true,image:$img,images:[$img]}}')"
  ITEM="$(json .item.id)"
  VERSION="$(json .version)"
}
add_dish Steak 12
STEAK="$ITEM"
add_dish Soup 5
SOUP="$ITEM"

CODES=()
TABLE_IDS=()
for n in 1 2 3 4 5 6 7 8 9; do
  as owner POST "/inside/businesses/$BIZ/tables" '200|201' "${JSON[@]}" "{\"name\":\"Table $n\",\"capacity\":4}"
  CODES+=("$(json '.table_code')")
  TABLE_IDS+=("$(json '.id')")
  # The printed address is /t/<code>; it is opened after every move below.
  [ -n "${CODES[$((n - 1))]}" ] && [ "${CODES[$((n - 1))]}" != null ] || fail "table $n has no code"
done
T1="${CODES[0]}" T2="${CODES[1]}" T3="${CODES[2]}" T4="${CODES[3]}" T5="${CODES[4]}" T7="${CODES[6]}" T8="${CODES[7]}" T9="${CODES[8]}"

invite() { # invite NAME ROLE: sets INVITE_TOKEN
  as owner POST "/inside/businesses/$BIZ/staff/invite" 201 "${JSON[@]}" \
    "{\"email\":\"$1@acceptance.test\",\"name\":\"$1\",\"role\":\"$2\"}"
  as owner GET "/inside/businesses/$BIZ/staff" 200
  local id
  id="$(json ".pending_invitations[]|select(.email==\"$1@acceptance.test\")|.id")"
  as owner GET "/inside/businesses/$BIZ/staff/invitations/$id/link" 200
  INVITE_TOKEN="$(json .invitation_url)"
  INVITE_TOKEN="${INVITE_TOKEN##*token=}"
  [[ -n "$INVITE_TOKEN" && "$INVITE_TOKEN" != null ]] || fail "the invitation of $1 has no link"
  SECRETS+=("$INVITE_TOKEN")
}
join() { # join WHO: accept the invitation in INVITE_TOKEN; sets STAFF_ID
  as "$1" POST /staff/accept-invitation 201 "${JSON[@]}" "{\"token\":\"$INVITE_TOKEN\",\"name\":\"$1\"}"
  STAFF_ID="$(json .staff.id)"
}
sign_in_link() { # sets LINK_TOKEN
  as owner POST "/inside/businesses/$BIZ/staff/$SERVER_ID/sign-in-link" 201
  LINK_TOKEN="$(json .sign_in_url)"
  LINK_TOKEN="${LINK_TOKEN##*staff_sign_in=}"
  SECRETS+=("$LINK_TOKEN")
}
invite manager manager
join manager
MANAGER_ID="$STAFF_ID"
invite server server
join server
SERVER_ID="$STAFF_ID"
as owner POST "/inside/businesses/$BIZ/staff/$SERVER_ID/permissions" 200 "${JSON[@]}" \
  '{"permission":"analytics:read","reason":"acceptance"}'
# A changed permission signs the person out everywhere, on purpose: they come
# back with a new link.
as server GET "/inside/businesses/$BIZ/orders" 401
sign_in_link
as server POST /staff/redeem-sign-in-link 200 "${JSON[@]}" "{\"token\":\"$LINK_TOKEN\"}"
invite newcomer server # stays unanswered: INVITE_TOKEN keeps its link

as owner POST "/inside/businesses/$BIZ/cash-register/sessions" '200|201' "${JSON[@]}" '{"opening_float":"100.00"}'
as owner GET "/inside/businesses/$BIZ/alerts/settings" 200
as owner PUT "/inside/businesses/$BIZ/alerts/settings" 200 "${JSON[@]}" \
  "$(jq -c '.volume=0.35|.sound_enabled=true|.event_settings.bill_new.enabled=false' "$WORK/body")"
as owner PUT "/inside/businesses/$BIZ/reservations/settings" 200 "${JSON[@]}" '{"enabled":true}'
DAY="$(python3 -c 'import datetime as d; print((d.datetime.now(d.timezone.utc)+d.timedelta(days=2)).strftime("%Y-%m-%d"))')"
as owner POST "/inside/businesses/$BIZ/reservations" 201 "${JSON[@]}" \
  "{\"customer_name\":\"Robin Guest\",\"customer_phone\":\"+15555550100\",\"customer_email\":\"robin@acceptance.test\",\"party_size\":2,\"reservation_time\":\"${DAY}T19:00:00Z\",\"table_id\":${TABLE_IDS[5]}}"
RESERVATION="$(json .id)"
RESERVATION_CODE="$(json .confirmation_code)"

BILLS=()
ORDERS=()
remember() { BILLS+=("$BILL"); ORDERS+=("$ORDER"); }
guest_order "$T1" "[$(dish steak 2),$(dish soup 1)]" open
status owner "$ORDER" approved in_kitchen
OPEN_BILL="$BILL" OPEN_ORDER="$ORDER" OPEN_TOKEN="$TOKEN"
remember
bill_is "$OPEN_BILL" 31.9 0 open
guest_order "$T2" "[$(dish steak 1),$(dish soup 1)]" partly
status owner "$ORDER" approved
pay server "$BILL" 10.00 partly
expect '.payment_breakdown.is_complete==false and .payment_breakdown.remaining==8.7' "8.70 should be left"
PARTLY_BILL="$BILL"
remember
bill_is "$PARTLY_BILL" 18.7 10 partial
guest_order "$T3" "[$(dish steak 1)]" paid
status owner "$ORDER" approved in_kitchen ready delivered
pay server "$BILL" 13.20 paid
PAID_BILL="$BILL"
remember
bill_is "$PAID_BILL" 13.2 13.2 'paid|closed'
guest_order "$T4" "[$(dish soup 1)]" waiting
expect '.order.status=="pending"' "a guest's order should wait for approval"
WAITING_ORDER="$ORDER" WAITING_BILL="$BILL"
remember
# A dish that is taken off, so that its order is cancelled. Before 1.3.0 the
# reason was also written on the order.
VOID_REASON="burnt in the pan"
guest_order "$T7" "[$(dish soup 1)]" void
VOID_ORDER="$ORDER"
status owner "$ORDER" approved
as owner GET "/inside/bills/$BILL" 200
as owner PATCH "/inside/bills/$BILL/items/$(json '.items[0].id')" 200 "${JSON[@]}" \
  "{\"void\":true,\"reason\":\"$VOID_REASON\"}"
[[ "$(sql "select status from orders where id=$VOID_ORDER")" == cancelled ]] || fail "the order without dishes should be cancelled"
remember
# An order that staff cancel keeps its reason, and a refund keeps its amount.
guest_order "$T8" "[$(dish steak 1),$(dish soup 1)]" refunded
status owner "$ORDER" approved
pay server "$BILL" 18.70 refunded
REFUNDED_BILL="$BILL"
remember
payment="$(sql "select id from alternative_payments where bill_id=$REFUNDED_BILL")"
as owner POST "/inside/bills/$REFUNDED_BILL/refund" 200 -H "Idempotency-Key: $PROJECT-first-refund" "${JSON[@]}" \
  "{\"alternative_payment_id\":$payment,\"reason\":\"guest left\"}"
guest_order "$T9" "[$(dish soup 2)]" cancelled
as owner PUT "/inside/businesses/$BIZ/orders/$ORDER/status" 200 "${JSON[@]}" \
  '{"status":"cancelled","reason":"kitchen closed"}'
[[ "$(sql "select cancel_reason from orders where id=$ORDER")" == "kitchen closed" ]] || fail "the reason of a cancelled order is not stored"
remember
as owner PUT "/inside/businesses/$BIZ/inventory/settings" 200 "${JSON[@]}" '{"inventory_enabled":true}'
as owner POST "/inside/businesses/$BIZ/inventory/items" '200|201' "${JSON[@]}" \
  '{"name":"Flour","unit":"kg","current_quantity":12.5,"cost_per_unit":2}'
curl -sSk --max-time 60 -o "$WORK/page.html" "$BASE/t/$T1/menu" || fail "the table page of $FROM did not load"
OLD_ASSET="$(grep -oE '/_next/static/[A-Za-z0-9_./%-]+\.js' "$WORK/page.html" | grep -v '%' | sort -u | tail -n 1)"
[[ -n "$OLD_ASSET" ]] || fail "no script found in the table page of $FROM"
pages
SCHEMA_FROM="$(sql "select version from schema_migrations")"
schema_is "$SCHEMA_FROM"
((SCHEMA_FROM <= SCHEMA_TO)) || fail "$FROM has a newer database than this checkout"
snapshot "$FROM"
OLD_BILLS=("${BILLS[@]}") OLD_ORDERS=("${ORDERS[@]}")
log "data is in place: ${#BILLS[@]} bills, ${#ORDERS[@]} orders, 9 tables, 2 staff, 1 open invitation"

# still_there WHEN: checks that hold after each change of version.
still_there() {
  local code who
  for who in owner manager server; do same_session "$who"; done
  log "owner, manager and server are still signed in"
  as guest GET "/guest/bill/$OPEN_TOKEN" 200
  expect "(.bill // .).id==$OPEN_BILL" "the guest's bill link should open the same bill"
  as guest GET "/guest/table/$T1/bill" 200
  expect ".bill.id==$OPEN_BILL" "the printed code should show the open bill"
  as guest GET "/staff/invitation-preview?token=$INVITE_TOKEN" 200
  check_photo
  pages
  # A tab that was open during the change asks for a script of the old build.
  code="$(curl -sSk --max-time 30 -o /dev/null -w '%{http_code}' "$BASE$OLD_ASSET")" || fail "GET an old script failed"
  [[ "$code" == 200 || "$code" == 404 ]] || fail "GET an old script: HTTP $code"
  code="$(curl -sSk --max-time 30 -o /dev/null -w '%{http_code}' "$BASE/t/$T1/menu")" || fail "the table page failed"
  [[ "$code" == 200 ]] || fail "the table page after an old script was asked for: HTTP $code"
  log "guest link, printed codes, invitation, photo and old pages work"
}

# new_backup VERSION: the last installer run left a complete set of VERSION.
# Sets SET, its name.
new_backup() {
  local set
  ls "$DIR/backups/daily" >"$WORK/sets.after"
  set="$(comm -13 "$WORK/sets.before" "$WORK/sets.after" | while IFS= read -r name; do
    ! grep -qx "payverge_version=$1" "$DIR/backups/daily/$name/MANIFEST" || echo "$name"
  done | tail -n 1)"
  [[ -n "$set" ]] || fail "no new backup set of version $1 in backups/daily"
  (cd "$DIR/backups/daily/$set" && if command -v sha256sum >/dev/null; then sha256sum -c SHA256SUMS; else shasum -a 256 -c SHA256SUMS; fi) \
    >/dev/null || fail "backup set $set: a checksum is wrong"
  [[ "$(compose exec -T postgres pg_restore -l <"$DIR/backups/daily/$set/db.dump" | grep -c 'TABLE DATA public bills ')" == 1 ]] ||
    fail "backup set $set does not hold the bills"
  SET="$set"
  log "backup set $set was taken with $1 and is readable"
}
fresh() { # sessions with a full 15 minutes, and the list of backup sets
  local who
  for who in owner manager server; do as "$who" POST /auth/refresh 200; done
  ls "$DIR/backups/daily" >"$WORK/sets.before" 2>/dev/null || : >"$WORK/sets.before"
}
upgrade() {
  local who
  fresh
  # Devices that are not used until after the rollback.
  for who in owner manager server; do cp "$WORK/$who.jar" "$WORK/$who.idle"; done
  installer "upgrade" "${mirror_env[@]}" -- install.sh --version "$TO"
  services_healthy "$TO"
  new_backup "$FROM"
  grep -qF -- "docker compose --profile restore run --rm restore daily/$SET --yes" "$WORK/install.log" ||
    fail "the installer did not show how to restore daily/$SET"
  schema_is "$SCHEMA_TO"
  installer "check" -- install.sh --check
  ai_configured
}

# ---- 3. upgrade ----------------------------------------------------------------
step "upgrade in place: bash install.sh --version $TO"
upgrade
OLD_SET="$SET" # taken before the upgrade: the way back
step "after the upgrade: everything is still there"
still_there
snapshot upgraded
same_as "$FROM" upgraded
intended_changes
lost_cent_is_noticed upgraded

step "after the upgrade: work goes on"
status manager "$WAITING_ORDER" approved
bill_is "$WAITING_BILL" 5.5 0 open
log "the waiting order was approved"
pay server "$PARTLY_BILL" 8.70 rest
expect '.payment_breakdown.is_complete==true and .payment_breakdown.remaining==0' "8.70 should settle the bill"
bill_is "$PARTLY_BILL" 18.7 18.7 'paid|closed'
log "the partly paid bill was finished with 8.70"
order_paid_on "$T5" after-upgrade
NEW_BILL="$BILL"
log "a new order was approved and paid"

# ---- 4. rows written by the new version --------------------------------------------
step "write with the new version"
guest_order "$T1" "[$(dish soup 1)]" second-round
[[ "$BILL" == "$OPEN_BILL" ]] || fail "the second round went to bill $BILL, not $OPEN_BILL"
ORDERS+=("$ORDER")
status server "$ORDER" approved
bill_is "$OPEN_BILL" 37.4 0 open
log "second round on the open bill: 37.40"
line_of() { json ".items[]|select(.order_id==$OPEN_ORDER and .name==\"$1\")|.id"; }
soup_line="$(line_of Soup)"
steak_line="$(line_of Steak)"
# A manager without a PIN is stopped; the owner sets one.
as manager PATCH "/inside/bills/$OPEN_BILL/items/$soup_line" 403 "${JSON[@]}" '{"void":true,"reason":"cold"}'
expect '.code=="pin_not_set"' "a manager without a PIN should be asked for one"
MANAGER_PIN="$(printf '%04d' $((RANDOM % 9000 + 1000)))"
as owner POST "/inside/staff/$MANAGER_ID/pin" 200 "${JSON[@]}" "{\"pin\":\"$MANAGER_PIN\"}"
as manager PATCH "/inside/bills/$OPEN_BILL/items/$soup_line" 200 -H "X-Manager-Pin: $MANAGER_PIN" "${JSON[@]}" '{"void":true,"reason":"cold"}'
bill_is "$OPEN_BILL" 31.9 0 open
log "the manager took a dish off: 31.90"
as server PATCH "/inside/bills/$OPEN_BILL/items/$steak_line" 403 "${JSON[@]}" '{"void":true,"reason":"changed mind"}'
expect '.code=="manager_required"' "the server should be sent to a manager"
bill_is "$OPEN_BILL" 31.9 0 open
log "the server may not: the bill stays at 31.90"
payment="$(sql "select id from alternative_payments where bill_id=$PAID_BILL")"
as owner POST "/inside/bills/$PAID_BILL/refund" 200 -H "Idempotency-Key: $PROJECT-refund" "${JSON[@]}" \
  "{\"alternative_payment_id\":$payment,\"reason\":\"wrong table\"}"
[[ "$(sql "select status, amount from alternative_payments where id=$payment")" == "refunded|1320" ]] ||
  fail "the refund of 13.20 is not recorded"
as owner GET "/inside/bills/$PAID_BILL" 200
expect '.bill.paid_amount==0' "a refunded bill should show nothing paid"
log "13.20 refunded"
as server POST "/inside/businesses/$BIZ/orders" '200|201' -H "X-Request-Id: $PROJECT-staff" "${JSON[@]}" \
  "$(jq -n --argjson b "$OPEN_BILL" --argjson i "$(dish soup 1)" '{bill_id:$b,items:[$i],items_on_bill:false}')"
ORDER="$(json .order.id)"
ORDERS+=("$ORDER")
status manager "$ORDER" approved in_kitchen ready
bill_is "$OPEN_BILL" 37.4 0 open
as server GET "/inside/businesses/$BIZ/me/notifications" 200
expect '[.data[]|select(.kind=="order.ready")]|length==1' "the server should be told that the food is ready"
log "the server was told that the food is ready"
as owner2 GET /inside/businesses 200
NEW_PASSWORD="Aa1!$(openssl rand -hex 12)"
SECRETS+=("$NEW_PASSWORD")
as owner POST /auth/password/change 200 "${JSON[@]}" \
  "$(jq -n --arg o "$PASSWORD" --arg n "$NEW_PASSWORD" '{current_password:$o,new_password:$n}')"
as owner GET /auth/me 200
as owner2 GET /inside/businesses 401
log "password changed: this device stays signed in, the other one is out"
sign_in_link
as server2 POST /staff/redeem-sign-in-link 200 "${JSON[@]}" "{\"token\":\"$LINK_TOKEN\"}"
as server2 GET "/inside/businesses/$BIZ/orders" 200
log "a staff sign-in link works"

# ---- 5. rollback ---------------------------------------------------------------
if ((SCHEMA_FROM < SCHEMA_TO)); then
  step "without a restore the installer refuses: bash install.sh --version $FROM --allow-downgrade"
  running() { docker inspect -f '{{.Id}} {{.State.StartedAt}}' "$(compose ps -q backend)" "$(compose ps -q frontend)"; }
  running >"$WORK/running.before"
  ls "$DIR/backups/daily" >"$WORK/sets.before"
  ! run_installer -- install.sh --version "$FROM" --allow-downgrade || fail "the installer put $FROM on a database at migration $SCHEMA_TO"
  grep -qF "$FROM cannot run on this database" "$WORK/install.log" || fail "the installer did not say why it refused"
  running | cmp -s - "$WORK/running.before" || fail "the refused downgrade restarted the app"
  ls "$DIR/backups/daily" >"$WORK/sets.after"
  cmp -s "$WORK/sets.before" "$WORK/sets.after" || fail "the refused downgrade took a backup"
  services_healthy "$TO"
  log "refused with a plain message, and the app went on running"

  step "without a restore $FROM does not start, also when .env is set back by hand"
  sql "$(cat "$WORK/facts.sql")" >"$WORK/facts.before"
  set_version "$FROM"
  compose up -d --no-deps backend >/dev/null 2>&1 || true
  message="no migration found for version $SCHEMA_TO"
  for ((i = 0; ; i++)); do
    compose logs --no-color backend >"$WORK/backend.log" 2>&1 || true
    ! grep -qF "$message" "$WORK/backend.log" || break
    ((i < 60)) || fail "$FROM should stop with \"$message\""
    sleep 2
  done
  [[ "$(call guest GET /health/ready)" != 200 ]] || fail "$FROM answers on a database at migration $SCHEMA_TO"
  schema_is "$SCHEMA_TO"
  sql "$(cat "$WORK/facts.sql")" | cmp -s - "$WORK/facts.before" || fail "$FROM changed the database before it stopped"
  log "$FROM stops with \"$message\", as documented, and changes nothing"
fi

step "go back: restore daily/$OLD_SET, taken before the upgrade"
# The commands of docs/self-hosting/upgrades.md and deploy/README.md.
compose stop backend frontend >/dev/null 2>&1 || fail "the app could not be stopped"
set_version "$FROM"
compose --profile restore run --rm -T restore "daily/$OLD_SET" --yes >"$WORK/restore.log" 2>&1 </dev/null || {
  redact <"$WORK/restore.log" >&2
  fail "the restore failed"
}
compose up -d >/dev/null 2>&1 || fail "$FROM did not start on the restored data"
services_healthy "$FROM"
# The deploy files of the old version, last. .env names it, so no flag is needed.
installer "old files" -- install.sh --version "$FROM"
services_healthy "$FROM"
schema_is "$SCHEMA_FROM"
ai_configured

step "after the rollback: $FROM has everything from before the upgrade"
BILLS=("${OLD_BILLS[@]}") ORDERS=("${OLD_ORDERS[@]}")
# The owner's password from before is the valid one again.
login owner "$PASSWORD"
as guest POST /auth/login 401 "${JSON[@]}" \
  "$(jq -n --arg e "$ADMIN_EMAIL" --arg p "$NEW_PASSWORD" '{email:$e,password:$p}')"
log "the password from before the upgrade signs in, the later one does not"
for who in owner manager server; do
  cp "$WORK/$who.idle" "$WORK/$who.jar"
  as "$who" POST /auth/refresh 200
done
still_there
snapshot rolled-back
same_as "$FROM" rolled-back
[[ "$(sql "select count(*) from bills where id=$NEW_BILL")" == 0 ]] || fail "bill $NEW_BILL from after the upgrade should be gone, as documented"
for path in "bills?page=1&page_size=50" "bills/open?page=1&page_size=100" "orders?page=1&page_size=100" \
  "alerts" "cash-register/sessions" "tables/status"; do
  as owner GET "/inside/businesses/$BIZ/$path" 200
done
for id in "${BILLS[@]}"; do as owner GET "/inside/bills/$id/audit" 200; done
sign_in_link
as server2 POST /staff/redeem-sign-in-link 200 "${JSON[@]}" "{\"token\":\"$LINK_TOKEN\"}"
log "bill lists, order lists, history, alerts and drawer answer; a new staff sign-in link works"

step "after the rollback: work goes on"
status manager "$WAITING_ORDER" approved
bill_is "$WAITING_BILL" 5.5 0 open
pay server "$PARTLY_BILL" 8.70 rest-again
bill_is "$PARTLY_BILL" 18.7 18.7 'paid|closed'
order_paid_on "$T5" after-rollback
log "the partly paid bill was finished, and a new order was approved and paid on $FROM"
snapshot second-time

# ---- 6. upgrade again ------------------------------------------------------------
step "upgrade again"
upgrade
still_there
snapshot upgraded-again
same_as second-time upgraded-again
intended_changes
as newcomer POST /staff/accept-invitation 201 "${JSON[@]}" "{\"token\":\"$INVITE_TOKEN\",\"name\":\"newcomer\"}"
log "the invitation sent on $FROM was accepted"
order_paid_on "$T5" after-second-upgrade
log "a new order was approved and paid"
