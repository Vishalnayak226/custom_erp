#!/usr/bin/env bash
# Prove that the newest encrypted backup actually restores (Stage 32.3).
#
# The Linux counterpart of manage.ps1's Invoke-RestoreDrill, which only ever
# ran on the Windows dev machine -- so the production droplet had no way to
# check its own backups at all. An untested backup is not a backup; this
# restores into a THROWAWAY database and compares row counts against the live
# one, then drops the scratch database again.
#
#   Run it as root the way docs/operations/backup-restore.md ("Prove a backup
#   actually restores") shows: as postgres with DRILL_ADMIN_URL, with the newest
#   backup, this script and erp-server staged where postgres can read them, and
#   erp.env exported with sudo -E so the audit key reaches -verify-restore. The
#   app role (erp) cannot create the scratch database, so `sudo -u erp` fails.
#
# It never changes the live database's data; it only adds one row with its
# own result to public.ops_run_log (330.1). The only destructive act is
# dropping its own scratch database, whose name it also creates.
set -euo pipefail
# sudo keeps the caller's directory; run from /root as postgres, find cannot
# return to it and the drill stopped with no message (ask 380). Every path
# below is absolute.
cd /

: "${DATABASE_URL:?set DATABASE_URL (source /etc/erp/erp.env)}"
: "${BACKUP_ENCRYPTION_KEY:?set BACKUP_ENCRYPTION_KEY in /etc/erp/erp.env}"

BACKUP_DIR="${BACKUP_DIR:-/opt/erp/backups}"
DRILL_DB="${DRILL_DB:-erp_restore_drill_$(date -u +%Y%m%d%H%M%S)}"

# 49.17.2 / 47.17.3: every run, pass or fail, leaves one record in the format the
# release-candidate gate reads (internal/releasegate.Evidence, stored by the
# release as release/evidence/backup_restore.json). The server has no git
# checkout, so the commit is ERP_COMMIT when set and otherwise empty; the Deploy
# click ingests the file (`releasegate record -from`) and names the build it
# deployed. Recording never changes the drill's own outcome.
DRILL_EVIDENCE_FILE="${DRILL_EVIDENCE_FILE:-$BACKUP_DIR/restore-drill-evidence.json}"
DRILL_RESULT=fail
DRILL_NOTE="stopped before a result"
json_safe() { printf '%s' "$1" | tr -d '"\\\r\n' | cut -c1-300; }
record_evidence() {
  local fmt='{\n  "kind": "backup_restore",\n  "date": "%s",\n  "commit": "%s",\n  "result": "%s",\n  "by": "%s",\n  "note": "%s"\n}\n'
  if printf "$fmt" "$(date -u +%Y-%m-%d)" "$(json_safe "${ERP_COMMIT:-}")" "$DRILL_RESULT" \
      "$(json_safe "restore_drill.sh@$(hostname 2>/dev/null || echo host)")" "$(json_safe "$DRILL_NOTE")" \
      > "$DRILL_EVIDENCE_FILE" 2>/dev/null; then
    echo "Evidence for the release gate: $DRILL_EVIDENCE_FILE ($DRILL_RESULT)"
  else
    echo "WARNING: could not write $DRILL_EVIDENCE_FILE - the release gate will not see this run." >&2
  fi
  record_run_log
}
# 330.1: the System Status screen and the go-live check read drills from
# public.ops_run_log; this script used to leave only the file above, so every
# client was told its restore drill was overdue. The URL goes last (psql built
# without GNU argument reordering ignores options after it).
DRILL_STARTED="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
record_run_log() {
  local status=failed
  [ "$DRILL_RESULT" = pass ] && status=success
  psql -X -q -v ON_ERROR_STOP=1 -v status="$status" -v detail="$(json_safe "$DRILL_NOTE")" \
      -v env="${ENV:-production}" -v started="$DRILL_STARTED" "$DATABASE_URL" >/dev/null 2>&1 <<'SQL' \
    || echo "WARNING: could not record this drill in public.ops_run_log - System Status will not see it." >&2
INSERT INTO public.ops_run_log (run_type, environment, status, detail, started_at)
VALUES ('restore_drill', :'env', :'status', :'detail', :'started'::timestamptz);
SQL
}
trap record_evidence EXIT

fail() { echo "DRILL FAILED: $*" >&2; DRILL_NOTE="$*"; exit 1; }

# The newest whole-database backup. Tenant exports (tenant_*.enc, see
# backup.sh --tenant) are deliberately excluded: they contain one schema, so
# row counts would never match the live database and the drill would "fail"
# on a perfectly good file.
newest="$(find "$BACKUP_DIR" \( -name 'wholeops_erp_*.dump.enc' -o -name 'custom_erp_*.dump.enc' \) -type f -printf '%T@ %p\n' 2>/dev/null | sort -rn | head -1 | cut -d' ' -f2-)"
[ -n "$newest" ] || fail "no whole-database backups found in $BACKUP_DIR - has the nightly cron ever run? (deploy/install_backup_cron.sh)"
echo "Newest backup: $newest"

# Checksum first, before spending time on a restore. A corrupted file found
# here is exactly the outcome this drill exists to surface early - the same
# check manage.ps1 added in Stage 25.8 (DR-0212).
if [ -f "$newest.sha256" ]; then
  echo "Verifying checksum..."
  (cd "$(dirname "$newest")" && sha256sum -c "$(basename "$newest").sha256") || fail "checksum mismatch - the backup file is corrupted."
else
  echo "WARNING: no .sha256 sidecar for this backup; skipping checksum verification."
fi

# Server-level connection able to CREATE/DROP the scratch database.
#
# This used to be derived from DATABASE_URL by swapping the database name,
# which assumes the application's own role may create databases. On a
# correctly hardened box it may not: production's `erp` role has
# rolcreatedb=false and rolsuper=false (verified 2026-08-07, Stage 26.11.3),
# so the drill died on "permission denied to create database" before it ever
# reached a restore. Granting the app role CREATEDB to make the drill work
# would weaken the running system to test a backup, which is backwards.
#
# So: point DRILL_ADMIN_URL at a connection that may create databases -
# typically the local superuser over the unix socket, which needs no password
# because pg_hba maps it by peer:
#
#   DRILL_ADMIN_URL='postgresql://postgres@/postgres?host=/var/run/postgresql'
#
# Unset, it falls back to the previous derive-from-DATABASE_URL behaviour,
# which is still correct anywhere the app role does hold CREATEDB.
#
# `[^/]*` rather than `[^/]+` so socket-style URIs, which have an empty host
# section, are rewritten correctly too.
admin_url="${DRILL_ADMIN_URL:-$(printf '%s' "$DATABASE_URL" | sed -E 's#(://[^/]*)/[^?]*#\1/postgres#')}"
# Derived from admin_url, not DATABASE_URL: whoever creates the scratch
# database is also who must restore into it.
drill_url="$(printf '%s' "$admin_url" | sed -E "s#(://[^/]*)/[^?]*#\1/$DRILL_DB#")"

cleanup() {
  record_evidence
  echo "Dropping scratch database $DRILL_DB..."
  psql "$admin_url" -q -c "DROP DATABASE IF EXISTS \"$DRILL_DB\"" || true
}
trap cleanup EXIT

echo "Creating scratch database $DRILL_DB..."
# Explicit encoding, and TEMPLATE template0 rather than the default template1:
# a bare CREATE DATABASE inherits whatever template1 is, and a WIN1252 template1
# silently produces a scratch database that cannot hold the UTF8 bytes in the
# dump - the drill would then fail (or worse, mangle) for a reason that has
# nothing to do with the backup being tested. template0 is the one template a
# differing encoding may legally be copied from. LC_* are 'C' because that
# locale exists on every platform; collation order does not affect whether a
# restore succeeds, which is all this drill asserts.
psql "$admin_url" -q -c "CREATE DATABASE \"$DRILL_DB\" WITH TEMPLATE template0 ENCODING 'UTF8' LC_COLLATE 'C' LC_CTYPE 'C'" || fail "could not create the scratch database."

echo "Restoring..."
# --no-owner because the scratch database's roles need not match production's;
# pg_restore reports non-fatal warnings on extensions/comments, so its exit
# code is checked but stderr is kept for the operator to read.
# 163.2: the key reaches openssl through its environment (env:), not as an
# argument - an argument is visible to every user in the process list.
export BACKUP_ENCRYPTION_KEY
openssl enc -d -aes-256-cbc -pbkdf2 -in "$newest" -pass env:BACKUP_ENCRYPTION_KEY \
  | pg_restore -d "$drill_url" --no-owner --clean --if-exists \
  || fail "pg_restore reported an error restoring $newest."

# Compare a few high-value tables against live. Row counts drifting by a
# little is expected (the backup is hours old and the app kept writing); the
# failure this catches is a restore that lands EMPTY, which is what a broken
# backup actually looks like.
echo
echo "Comparing row counts (live vs restored):"
ok=1
for tbl in tenant_default.documents tenant_default.users tenant_default.gl_postings; do
  live_n="$(psql "$DATABASE_URL" -tAc "SELECT COUNT(*) FROM $tbl" 2>/dev/null || echo "n/a")"
  drill_n="$(psql "$drill_url" -tAc "SELECT COUNT(*) FROM $tbl" 2>/dev/null || echo "n/a")"
  printf '  %-32s live=%-10s restored=%-10s\n' "$tbl" "$live_n" "$drill_n"
  if [ "$drill_n" = "n/a" ]; then
    echo "    ^ table missing from the restore" >&2
    ok=0
  elif [ "$live_n" != "n/a" ] && [ "$live_n" -gt 0 ] && [ "$drill_n" -eq 0 ]; then
    echo "    ^ restored empty while live has rows" >&2
    ok=0
  fi
done

echo
[ "$ok" -eq 1 ] || fail "the restored database is missing data - this backup would NOT have saved you."

# Stage 49.13.5: rows coming back is not enough. The release binary checks the
# restored copy itself - every ledger balances, the audit evidence verifies
# with this server's signing key (so the key needed to trust it is here), and
# the reconciliations run. FAIL lines stop the drill; "note" lines are the
# same differences live's own Reconciliation screen would show.
# 483.8: without the checker the drill only proved rows came back, which is
# not a verified recovery, so it records a failed drill, never a pass. An old
# binary without -verify-restore exits non-zero and fails the same way.
ERP_BIN="${ERP_BIN:-/opt/erp/erp-server}"
[ -x "$ERP_BIN" ] || fail "rows restored, but the integrity checks could not run: no erp-server at $ERP_BIN (set ERP_BIN) - not a verified recovery."
echo
echo "Checking the restored copy (ledgers, audit evidence, reconciliations):"
DATABASE_URL="$drill_url" "$ERP_BIN" -verify-restore || fail "the restored copy fails an integrity check - see the FAIL lines above."
DRILL_RESULT=pass
DRILL_NOTE="$(basename "$newest") restores cleanly, carries data and checks out"
echo "DRILL PASSED: $newest restores cleanly, carries data and checks out."
