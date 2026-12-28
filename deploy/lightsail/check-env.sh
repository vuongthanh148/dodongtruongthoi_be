#!/usr/bin/env bash
# Shows which variables in /opt/dodong/api.env are set, missing or too short.
# Prints names and lengths only, never a value.
#   sudo ./check-env.sh [path]
set -uo pipefail
export LC_ALL=C
FILE=${1:-/opt/dodong/api.env}
[ -f "$FILE" ] || { echo "missing: $FILE"; exit 1; }

problems=0
mode=$(stat -c '%a' "$FILE")
owner=$(stat -c '%U' "$FILE")
if [ "$mode" = 600 ] && [ "$owner" = root ]; then
  echo "OK       file mode 600, owner root"
else
  echo "PROBLEM  file mode is $mode, owner $owner: run  sudo chown root:root $FILE && sudo chmod 600 $FILE"
  problems=1
fi

# name:required(1/0):minimum length
SPEC="DATABASE_URL:1:20
JWT_SECRET:1:32
CORS_ORIGINS:1:8
APP_ENV:0:1
APP_NAME:0:1
CLOUDINARY_CLOUD_NAME:0:1
CLOUDINARY_API_KEY:0:1
CLOUDINARY_API_SECRET:0:8
TIKTOK_APP_ID:0:1
TIKTOK_APP_SECRET:0:16
TIKTOK_WEBHOOK_URL_TOKEN:0:16
TIKTOK_WEBHOOK_SECRET:0:1
TIKTOK_LIBRARY_ID:0:1
TIKTOK_FORM_PAGE_ID:0:1
TIKTOK_API_BASE:0:1
API_PUBLIC_URL:0:8
GOOGLE_SEO_KEY_B64:0:1000"

# length of the value of KEY (last assignment wins), or "none" when the key is absent
value_length() {
  awk -v k="$1" -F= '
    /^[[:space:]]*#/ { next }
    $1 == k { v = substr($0, length(k) + 2); found = 1 }
    END { if (found) print length(v); else print "none" }' "$FILE"
}

while IFS=: read -r name required min; do
  len=$(value_length "$name")
  if [ "$len" = none ] || [ "$len" = 0 ]; then
    if [ "$required" = 1 ]; then echo "MISSING  $name (required)"; problems=1
    else echo "unset    $name (optional)"; fi
  elif [ "$len" -lt "$min" ]; then
    echo "SHORT    $name is $len characters, expected at least $min"; problems=1
  else
    echo "set      $name ($len characters)"
  fi
done <<<"$SPEC"

# JWT_SECRET must not be the public example value.
if awk -F= '$1=="JWT_SECRET" && $2=="dev-secret-change-in-production" {f=1} END{exit !f}' "$FILE"; then
  echo "PROBLEM  JWT_SECRET is the example value"; problems=1
fi
# Names only for anything not in the list above.
known=$(echo "$SPEC" | cut -d: -f1)
awk -F= '/^[[:space:]]*#/ || NF < 2 {next} {print $1}' "$FILE" | sort -u | while read -r k; do
  echo "$known" | grep -qx "$k" || echo "note     $k is set but not in the usual list"
done
for k in ADMIN_USERNAME ADMIN_PASSWORD; do
  [ "$(value_length $k)" != none ] && echo "note     $k is set; not needed (the admin already exists)"
done

echo
[ $problems = 0 ] && echo "All required values look present." || echo "Fix the lines marked MISSING/SHORT/PROBLEM."
exit $problems
