#!/usr/bin/env bash
# Build the newest commit of $BRANCH (default main), test it beside the running API, and only
# then switch. Safe to run by hand or from the systemd timer.
#
#   deploy.sh              deploy if there is a new commit
#   deploy.sh --rollback   go back to the previous image
#   BRANCH=feat/x deploy.sh   deploy another branch (first tests)
#   FORCE=1 deploy.sh      retry a commit that failed before
#
# Run as root. Uses /opt/dodong/api.env for secrets.
set -Eeuo pipefail
export LC_ALL=C # the server speaks Vietnamese; scripts read plain output

ROOT=/opt/dodong
REPO=$ROOT/repo
if [ -z "${BRANCH:-}" ] && [ -f "$ROOT/deploy.conf" ]; then
  BRANCH=$(sed -n 's/^BRANCH=//p' "$ROOT/deploy.conf" | tail -1)
fi
BRANCH=${BRANCH:-main}
COMPOSE_FILE=$REPO/deploy/lightsail/docker-compose.yml
ENV_FILE=$ROOT/api.env
LOCK=/var/lock/dodong-deploy.lock
FAILED_FILE=$ROOT/last-failed-commit
CADDY_HASH_FILE=$ROOT/caddyfile.sha
IMAGE=dodong-api

log() { echo "$(date '+%F %T') deploy: $*"; }
dc() { docker compose -f "$COMPOSE_FILE" "$@"; }

wait_healthy() { # container, seconds
  local name=$1 secs=$2 i
  for ((i = 0; i < secs; i += 2)); do
    [ "$(docker inspect -f '{{.State.Health.Status}}' "$name" 2>/dev/null || true)" = healthy ] && return 0
    sleep 2
  done
  return 1
}

# One real read through the container: the database must answer, not only the process.
wait_read() { # container, seconds
  local name=$1 secs=$2 i
  for ((i = 0; i < secs; i += 3)); do
    docker exec "$name" wget -q -O /dev/null http://127.0.0.1:8080/api/v1/categories 2>/dev/null && return 0
    sleep 3
  done
  return 1
}

image_commit() { docker image inspect "$1" --format '{{ index .Config.Labels "commit" }}' 2>/dev/null || true; }

running_commit() {
  local id
  id=$(docker inspect -f '{{.Image}}' dodong-api 2>/dev/null) || return 0
  image_commit "$id"
}

api_healthy() { [ "$(docker inspect -f '{{.State.Health.Status}}' dodong-api 2>/dev/null || true)" = healthy ]; }

remove_candidate() { dc --profile candidate rm -sf api-candidate >/dev/null 2>&1 || true; }

rollback() {
  local prev cur
  prev=$(docker image inspect $IMAGE:previous --format '{{.Id}}' 2>/dev/null) || { log "no previous image to go back to"; exit 1; }
  cur=$(docker image inspect $IMAGE:current --format '{{.Id}}' 2>/dev/null || true)
  # Swap, so running --rollback twice returns to where it started.
  docker tag "$prev" $IMAGE:current
  [ -n "$cur" ] && docker tag "$cur" $IMAGE:previous
  dc up -d --no-deps --force-recreate api
  if wait_healthy dodong-api 60 && wait_read dodong-api 30; then
    log "rolled back to $(image_commit $IMAGE:current)"
  else
    log "rolled back, but the API is not healthy: check 'docker logs dodong-api'"
    exit 1
  fi
}

prune() {
  local tag
  # Keep the 3 newest commit images; current/previous are protected by their own tags.
  docker image ls $IMAGE --format '{{.Tag}}' | grep -vE '^(current|previous|<none>|none)$' | tail -n +4 |
    while read -r tag; do docker rmi "$IMAGE:$tag" >/dev/null 2>&1 || true; done || true
  docker image prune -f >/dev/null 2>&1 || true
  docker builder prune -f --filter until=72h >/dev/null 2>&1 || true
}

reload_caddy_if_changed() {
  local new old=""
  new=$(sha256sum "$REPO/deploy/lightsail/caddy/Caddyfile" | cut -d' ' -f1)
  [ -f "$CADDY_HASH_FILE" ] && old=$(cat "$CADDY_HASH_FILE")
  [ "$new" = "$old" ] && return 0
  if docker exec dodong-caddy caddy validate --config /etc/caddy/Caddyfile >/dev/null 2>&1 &&
    docker exec dodong-caddy caddy reload --config /etc/caddy/Caddyfile >/dev/null 2>&1; then
    echo "$new" >"$CADDY_HASH_FILE"
    log "Caddyfile reloaded"
  else
    log "WARNING: new Caddyfile did not validate or reload; Caddy keeps the old one"
  fi
}

main() {
  [ "$(id -u)" = 0 ] || { echo "run as root (sudo)"; exit 1; }
  exec 9>"$LOCK"
  flock -n 9 || { log "another deploy is running"; exit 0; }
  [ -f "$ENV_FILE" ] || { log "$ENV_FILE is missing: see README.md"; exit 1; }

  if [ "${1:-}" = "--rollback" ]; then rollback; return; fi

  git -C "$REPO" fetch --quiet --prune origin "$BRANCH"
  local full short
  full=$(git -C "$REPO" rev-parse FETCH_HEAD)
  short=${full:0:12}

  if [ "$(running_commit)" = "$full" ] && api_healthy; then
    return 0 # nothing new; stay quiet because the timer runs this every 3 minutes
  fi
  if [ -z "${FORCE:-}" ] && [ -f "$FAILED_FILE" ] && [ "$(cat "$FAILED_FILE")" = "$full" ]; then
    log "commit $short failed before; waiting for a newer commit (FORCE=1 to retry)"
    return 0
  fi

  log "deploying $short from $BRANCH"
  git -C "$REPO" checkout -q -f --detach FETCH_HEAD

  fail() { echo "$full" >"$FAILED_FILE"; remove_candidate; log "FAILED: $1. Live API untouched."; exit 1; }

  # 1. Build, limited so it fits in 1 GB (swap helps).
  nice -n 10 docker build \
    --build-arg GOMAXPROCS=1 --build-arg GOFLAGS=-p=1 \
    --build-arg APP_COMMIT="$full" --label commit="$full" \
    -t "$IMAGE:$short" "$REPO" || fail "build"

  # 2. Test it on a side container, same network and same secrets, cache off.
  remove_candidate
  CANDIDATE_TAG=$short dc --profile candidate up -d --no-deps api-candidate || fail "candidate did not start"
  wait_healthy dodong-api-candidate 90 || fail "candidate not healthy within 90 s"
  wait_read dodong-api-candidate 60 || fail "candidate could not read /api/v1/categories"
  docker exec dodong-api-candidate wget -q -O - http://127.0.0.1:8080/version | grep -q "$full" || fail "candidate reports a different commit"
  remove_candidate

  # 3. Switch.
  local old_id=""
  old_id=$(docker image inspect $IMAGE:current --format '{{.Id}}' 2>/dev/null || true)
  [ -n "$old_id" ] && docker tag "$old_id" $IMAGE:previous
  docker tag "$IMAGE:$short" $IMAGE:current
  dc up -d --no-deps --force-recreate api
  dc up -d --no-deps caddy

  if wait_healthy dodong-api 60 && wait_read dodong-api 30; then
    rm -f "$FAILED_FILE"
    reload_caddy_if_changed
    log "now running $short"
    prune
    return 0
  fi

  echo "$full" >"$FAILED_FILE"
  if [ -n "$old_id" ]; then
    log "new API not healthy within 60 s: rolling back"
    docker tag "$old_id" $IMAGE:current
    dc up -d --no-deps --force-recreate api
    wait_healthy dodong-api 60 && log "rolled back to the previous image" || log "ROLLBACK ALSO UNHEALTHY: check 'docker logs dodong-api'"
  else
    log "new API not healthy and there is no previous image (first deploy): check 'docker logs dodong-api'"
  fi
  exit 1
}

main "$@"
exit
