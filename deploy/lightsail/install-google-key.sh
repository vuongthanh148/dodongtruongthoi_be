#!/usr/bin/env bash
# Installs (or replaces) the Google service account key for the SEO dashboard (/admin/seo).
# The JSON file comes in on standard input, straight from the owner's computer:
#
#   ssh ubuntu@<server> 'sudo /opt/dodong/repo/deploy/lightsail/install-google-key.sh' < key.json
#
# It is stored as one base64 line in /opt/dodong/api.env (root, 600). Never printed, never in git.
# When the API does not come back healthy, the old settings return.
set -Eeuo pipefail
export LC_ALL=C
umask 077

ENV_FILE=${ENV_FILE:-/opt/dodong/api.env}
COMPOSE_FILE=${COMPOSE_FILE:-/opt/dodong/repo/deploy/lightsail/docker-compose.yml}
LOCK=${LOCK:-/var/lock/dodong-deploy.lock}
NAME=GOOGLE_SEO_KEY_B64

die() { echo "STOPPED: $*" >&2; exit 1; }

[ "$(id -u)" = 0 ] || [ -n "${TEST_RUN:-}" ] || die "run with sudo"
[ -f "$ENV_FILE" ] || die "$ENV_FILE is missing"
[ -t 0 ] && die "no key file given (use: ... < key.json)"

# Check the file and turn it into one line. Prints only the account address.
KEY=$(python3 -c '
import base64, json, sys
raw = sys.stdin.buffer.read(65536)
try:
    d = json.loads(raw)
    ok = d["type"] == "service_account" and "PRIVATE KEY" in d["private_key"] and "@" in d["client_email"]
except Exception:
    ok = False
if not ok:
    sys.exit("STOPPED: this is not a service account JSON key file. Nothing was changed.")
print("Key for: " + d["client_email"], file=sys.stderr)
keep = {k: d[k] for k in ("type", "client_email", "private_key")}
print(base64.b64encode(json.dumps(keep).encode()).decode())
')

restart_api() {
  docker compose -f "$COMPOSE_FILE" up -d --no-deps --force-recreate api >/dev/null 2>&1 || return 1
  local i
  for ((i = 0; i < 60; i += 2)); do
    [ "$(docker inspect -f '{{.State.Health.Status}}' dodong-api 2>/dev/null || true)" = healthy ] && return 0
    sleep 2
  done
  return 1
}

# Wait for a running deploy: both replace the API container.
exec 9>"$LOCK"
flock -w 600 9 || die "a deploy is still running; try again in a few minutes"

OLD=$(mktemp "$ENV_FILE.old.XXXXXX")
NEW=$(mktemp "$ENV_FILE.new.XXXXXX")
trap 'rm -f "$OLD" "$NEW"' EXIT
cat "$ENV_FILE" >"$OLD"
{
  grep -v "^$NAME=" "$ENV_FILE" | sed -e '$a\'
  printf '%s=%s\n' "$NAME" "$KEY"
} >"$NEW"
unset KEY
# Written into the existing file, so its owner and mode (root, 600) stay.
cat "$NEW" >"$ENV_FILE"

echo "Restarting the API..."
if restart_api; then
  echo "DONE. Open https://www.dodong.store/admin/seo and press \"Kiểm tra lại\"."
else
  cat "$OLD" >"$ENV_FILE"
  restart_api || true
  die "the API was not healthy with the new key, so the old settings are back"
fi
