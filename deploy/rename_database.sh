#!/usr/bin/env bash
# The production database's one-time rename, custom_erp -> wholeops_erp (480.3).
#
# remote_deploy.sh runs this on every deploy, after the binary's signature is
# checked and before anything is swapped. It does something only while erp.env
# still names the old database:
#
#   1. copies erp.env aside (erp.env.pre-wholeops),
#   2. stops erp (ALTER DATABASE ... RENAME needs no open connection), waits
#      up to a minute for others (a nightly backup) and ends the rest,
#   3. renames the database (database-level settings, grants and owner go
#      with it), lets any pg_hba.conf line that names it accept both names,
#   4. points every *DATABASE_URL* line of erp.env at the new name,
#   5. connects as the service user with the new address, and
#   6. starts erp again on the build that was running.
#
# The program never reads the database's name, only erp.env's address, so a
# later rollback of the binary keeps working on the renamed database.
#
# Prints one line and exits:
#   RENAME-SKIPPED ...   0  nothing to do (already renamed, not on this box, ...)
#   RENAME-DONE ...      0  renamed and erp.env updated; erp is running again
#   RENAME-REVERTED ...  2  a step failed and everything was put back; erp running
#   RENAME-FAILED ...    1  a step failed and it could not all be put back
#
#   bash rename_database.sh          the rename (above)
#   bash rename_database.sh revert   put the old name and erp.env back (remote_deploy.sh
#                                    runs it when erp is not healthy after the rename)
#
# ERP_ENV_FILE, PSQL_ADMIN (how to run psql as the postgres superuser) and
# PSQL_APP (how to run psql as the service user) exist so a fixture can run it.
set -euo pipefail

ENV_FILE="${ERP_ENV_FILE:-/etc/erp/erp.env}"
REMOTE_DIR="${REMOTE_DIR:-/opt/erp}"
OLD=custom_erp
NEW=wholeops_erp
ENV_COPY="$ENV_FILE.pre-wholeops"
URL_LINE='^[[:space:]]*(export[[:space:]]+)?[A-Z0-9_]*DATABASE_URL[A-Z0-9_]*='

if [ -z "${PSQL_APP:-}" ]; then
  owner="$(stat -c '%U' "$REMOTE_DIR" 2>/dev/null || echo root)"
  if [ "$owner" != root ] && command -v runuser >/dev/null 2>&1; then PSQL_APP="runuser -u $owner -- psql"; else PSQL_APP=psql; fi
fi

pg() { (cd / && ${PSQL_ADMIN:-sudo -u postgres psql} -X -A -t -q -v ON_ERROR_STOP=1 -d postgres -c "$1"); }
db_exists() { [ "$(pg "SELECT count(*) FROM pg_database WHERE datname = '$1'")" = 1 ]; }
env_names_old() { grep -E "$URL_LINE" "$ENV_FILE" | grep -qE "/$OLD([?\"']|[[:space:]]*\$)"; }
env_url() { (set -a; . "$ENV_FILE"; set +a; printf '%s' "${DATABASE_URL:-}"); }

free_database() {
  local i n
  for i in $(seq 1 30); do
    n="$(pg "SELECT count(*) FROM pg_stat_activity WHERE datname = '$1' AND pid <> pg_backend_pid()")"
    [ "$n" = 0 ] && return 0
    sleep 2
  done
  pg "SELECT count(pg_terminate_backend(pid)) FROM pg_stat_activity WHERE datname = '$1' AND pid <> pg_backend_pid()" >/dev/null
  sleep 1
}

hba_file() { pg "SHOW hba_file" 2>/dev/null || true; }

revert() {
  local ok=1 hba
  sudo systemctl stop erp || true
  if db_exists "$NEW" && ! db_exists "$OLD"; then
    free_database "$NEW"
    pg "ALTER DATABASE $NEW RENAME TO $OLD" >/dev/null || ok=0
  fi
  if [ -f "$ENV_COPY" ]; then cp -p "$ENV_COPY" "$ENV_FILE" || ok=0; fi
  hba="$(hba_file)"
  if [ -n "$hba" ] && [ -f "$hba.pre-wholeops" ]; then
    cp -p "$hba.pre-wholeops" "$hba" && pg "SELECT pg_reload_conf()" >/dev/null || ok=0
  fi
  sudo systemctl start erp || true
  if [ "$ok" = 1 ]; then echo "RENAME-REVERTED: the database is $OLD again and erp.env points at it"; return 2; fi
  echo "RENAME-FAILED: could not put $OLD and erp.env back - check the database name and $ENV_FILE against $ENV_COPY by hand"
  return 1
}

if [ "${1:-}" = revert ]; then
  rc=0; revert || rc=$?; exit "$rc"
fi

[ -f "$ENV_FILE" ] || { echo "RENAME-SKIPPED: no $ENV_FILE"; exit 0; }
env_names_old || { echo "RENAME-SKIPPED: erp.env does not name $OLD"; exit 0; }
case "$(env_url)" in
  *@localhost[:/]*|*@127.0.0.1[:/]*|*@\[::1\][:/]*|postgres:///*|postgresql:///*) ;;
  *) echo "RENAME-SKIPPED: the database is not on this box"; exit 0 ;;
esac
if db_exists "$NEW" && db_exists "$OLD"; then
  echo "RENAME-SKIPPED: both $OLD and $NEW exist - nothing renamed, look at them by hand"; exit 0
fi
if ! db_exists "$NEW" && ! db_exists "$OLD"; then
  echo "RENAME-SKIPPED: no database $OLD on this box"; exit 0
fi

cp -p "$ENV_FILE" "$ENV_COPY"
sudo systemctl stop erp || true
if db_exists "$OLD"; then
  free_database "$OLD"
  if ! pg "ALTER DATABASE $OLD RENAME TO $NEW" >/dev/null; then
    rm -f "$ENV_COPY"
    sudo systemctl start erp || true
    echo "RENAME-REVERTED: ALTER DATABASE failed - nothing was changed"; exit 2
  fi
fi

hba="$(hba_file)"
if [ -n "$hba" ] && [ -f "$hba" ] && grep -qE "^[^#]*[[:space:],]$OLD([[:space:],]|\$)" "$hba"; then
  cp -p "$hba" "$hba.pre-wholeops"
  sed -i -E "/^[[:space:]]*#/! s/([[:space:],])$OLD([[:space:],]|\$)/\1$OLD,$NEW\2/" "$hba"
  pg "SELECT pg_reload_conf()" >/dev/null || { rc=0; revert || rc=$?; exit "$rc"; }
fi

sed -i -E "/$URL_LINE/ s#/$OLD([?\"']|[[:space:]]*\$)#/$NEW\1#" "$ENV_FILE"
if env_names_old || [ "$( (cd / && $PSQL_APP "$(env_url)" -X -A -t -q -c 'SELECT current_database()') 2>/dev/null)" != "$NEW" ]; then
  rc=0; revert || rc=$?; exit "$rc"
fi

sudo systemctl start erp || true
echo "RENAME-DONE: $OLD is now $NEW and erp.env points at it (the old erp.env: $ENV_COPY)"
