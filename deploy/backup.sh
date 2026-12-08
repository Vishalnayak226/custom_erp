#!/usr/bin/env bash
# Nightly encrypted backup of the self-hosted ERP database -- the Linux
# counterpart of manage.ps1's Backup-Databases. pg_dump custom format, then
# AES-256 via openssl, with a sha256 sidecar and age-based retention.
#
# NOTE: the encryption format differs from manage.ps1's .NET AES, so these
# backups restore on Linux (via openssl below), not by the Windows manage.ps1.
# That's fine -- prod backups are restored on prod.
#
# Cron (as the erp user):
#   0 2 * * *  /bin/bash -c 'set -a; . /etc/erp/erp.env; set +a; /opt/erp/deploy/backup.sh'
#
# Install that cron line with deploy/install_backup_cron.sh rather than by
# hand -- it also verifies the environment file and does a first run.
#
# `set -a` is not optional and this comment used to get it wrong. /etc/erp/erp.env
# holds bare KEY=value lines with no `export` (it has to -- systemd reads the same
# file via EnvironmentFile=, which rejects an `export ` prefix), so a plain
# `source erp.env && backup.sh` leaves DATABASE_URL as a *shell* variable that this
# script -- a child process -- never sees, and the job dies on the `: "${DATABASE_URL:?...}"`
# check below. The old form sat in this header for months and would have failed
# every night had anyone pasted it into a crontab; see docs/operations/restore-drill-log.md
# (2026-08-07).
#
# Restore a whole-database backup:
#   openssl enc -d -aes-256-cbc -pbkdf2 -in FILE.dump.enc -pass pass:"$BACKUP_ENCRYPTION_KEY" \
#     | pg_restore -d "$DATABASE_URL" --clean --if-exists --no-owner
#
# Restore the off-box media copy (encrypted, see media_sync below):
#   deploy/restore_media.sh <downloaded <prefix>/media folder> /opt/erp/media_store
# and the audit archive copy (406.5, see audit_archive_sync below) the same way:
#   deploy/restore_media.sh <downloaded <prefix>/audit-archives folder> /opt/erp/audit-archives
#   deploy/restore_media.sh <downloaded <prefix>/keys folder> /opt/erp/.config/wholeops_erp
#
# ---------------------------------------------------------------------------
# Tenant-scoped export (26.1.6)
# ---------------------------------------------------------------------------
# Every tenant's data lives in its own `tenant_*` schema, so a single tenant
# can be exported (and restored) without touching anyone else's rows:
#
#   TENANT_SCHEMA=tenant_acme /opt/erp/deploy/backup.sh
#   # or:  /opt/erp/deploy/backup.sh --tenant tenant_acme
#
# This is deliberately the SAME script rather than a parallel one: the
# encryption, checksum sidecar and retention rules must not drift between a
# whole-DB backup and a per-tenant export, and a second script is exactly how
# that drift starts.
#
# The nightly cron above stays whole-database. Per-tenant exports are
# on-demand (an offboarding tenant asking for their data, a support copy
# before a risky data fix) -- there is no separate per-tenant schedule,
# because a whole-DB dump already contains every tenant, so a nightly
# per-tenant run would only duplicate it.
#
# Restore a tenant export -- into a scratch database first, never straight
# over a live schema:
#   openssl enc -d -aes-256-cbc -pbkdf2 -in FILE.dump.enc -pass pass:"$BACKUP_ENCRYPTION_KEY" \
#     | pg_restore -d "$SCRATCH_DATABASE_URL" --no-owner
set -euo pipefail
# Item 49.6.6: every file this script writes (the dump before it is sealed, the
# sealed copy, the sidecar) is readable by its owner only.
umask 077

# ---------------------------------------------------------------------------
# Failure alerting (Stage 43.2, closing 26.11.7's "nothing alerts if the
# nightly backup fails")
# ---------------------------------------------------------------------------
# Until now this script's only output was an appended line in
# /var/log/erp-backup.log, so a failed 02:00 run was invisible until somebody
# thought to look -- and hypercare-plan.md's "two consecutive failed nightly
# backups" rollback trigger cannot fire on a signal nobody receives.
#
# Posts to the same OPS_ALERT_WEBHOOK_URL the Go server uses
# (engines/alerting.go), with the same Slack-compatible {"text": ...} payload,
# so one webhook covers app alerts and backup alerts alike. Unset = silent
# no-op, exactly as SendOpsAlert behaves, so dev and CI need no configuration.
#
# Note this only covers a run that STARTS and then fails. A cron that never
# fires at all cannot report its own absence, which is why the Go server also
# watches the age of the newest run this script records in public.backup_runs
# (engines/alerting.go's StartBackupFreshnessMonitor, Stage 56.9) -- the two halves catch
# different failures and neither replaces the other.
alert_ops() {
  severity="$1"
  message="$2"
  echo "[$severity] $message" >&2
  [ -n "${OPS_ALERT_WEBHOOK_URL:-}" ] || return 0
  host="$(hostname -s 2>/dev/null || echo unknown-host)"
  text=":rotating_light: [$severity] backup.sh on $host: $message"
  # Escape backslashes then double quotes, and drop control characters, so the
  # payload is valid JSON without pulling in jq as a dependency.
  escaped="$(printf '%s' "$text" | sed -e 's/\\/\\\\/g' -e 's/"/\\"/g' | tr -d '\000-\037')"
  curl -fsS -m 10 -X POST -H 'Content-Type: application/json' \
    --data "{\"text\":\"$escaped\"}" "$OPS_ALERT_WEBHOOK_URL" >/dev/null 2>&1 \
    || echo "[WARN] backup alert webhook delivery failed" >&2
  return 0
}

# The ERR trap records *where* it broke; the EXIT trap is what actually sends,
# so a plain `exit 2` from the argument/schema guards below is reported too
# (ERR does not fire for `exit`). Only the first word of the failing command is
# reported -- enough to tell pg_dump from openssl from psql, while keeping
# credential-bearing arguments out of a payload that leaves this machine, the
# same restraint engines/alerting.go applies to stack traces.
failed_stage=""
failed_line=""
trap 'failed_stage="${BASH_COMMAND%% *}"; failed_line="$LINENO"' ERR

# ---------------------------------------------------------------------------
# Run record (Stage 56.9)
# ---------------------------------------------------------------------------
# Every run, successful or failed, writes one row to public.backup_runs. The
# Go server's backup monitor (engines/alerting.go's CheckBackupFreshness)
# reads the newest successful 'database' row instead of looking at this
# script's output folder, which a PaaS app service cannot see. Tenant exports
# are recorded with scope 'tenant' and never count as the nightly (26.1.6).
#
# Best-effort by design: a backup that completed is not turned into a failure
# because its record could not be written. A missing record is still caught,
# because the monitor then sees no fresh row and alerts BACKUP_STALE.
started_ms="$(date +%s%3N)"
# RUN_SCOPE overrides the scope ('media' for the media copy, Stage 75.1.5);
# OFFSITE_KEY / OFFSITE_OUTCOME say where this run's off-box copy went and
# whether it got there (Stage 75.1.4) - both blank when no bucket is set.
RUN_SCOPE=""
OFFSITE_KEY=""
OFFSITE_OUTCOME=""
record_run() {
  local outcome="$1" file_name="${2:-}" size_bytes="${3:-}" sha="${4:-}" detail="${5:-}"
  local scope=database duration_ms
  [ -n "${DATABASE_URL:-}" ] || return 0
  if [ -n "${TENANT_SCHEMA:-}" ]; then scope=tenant; fi
  if [ -n "$RUN_SCOPE" ]; then scope="$RUN_SCOPE"; fi
  duration_ms=$(( $(date +%s%3N) - started_ms ))
  # The database URL goes last: psql and pg_dump built without GNU argument
  # reordering (the Windows builds) ignore every option after it.
  if ! psql -X -q -v ON_ERROR_STOP=1 \
      -v scope="$scope" -v tenant_schema="${TENANT_SCHEMA:-}" -v outcome="$outcome" \
      -v file_name="$file_name" -v size_bytes="$size_bytes" -v duration_ms="$duration_ms" \
      -v sha="$sha" -v detail="$detail" -v host="$(hostname -s 2>/dev/null || echo unknown-host)" \
      -v started_ms="$started_ms" -v offsite_key="$OFFSITE_KEY" -v offsite_outcome="$OFFSITE_OUTCOME" \
      "$DATABASE_URL" >/dev/null 2>&1 <<'SQL'
INSERT INTO public.backup_runs
  (scope, tenant_schema, outcome, file_name, size_bytes, duration_ms, sha256, detail, host, started_at, finished_at,
   offsite_key, offsite_outcome)
VALUES
  (:'scope', NULLIF(:'tenant_schema', ''), :'outcome', NULLIF(:'file_name', ''),
   NULLIF(:'size_bytes', '')::bigint, :'duration_ms'::bigint, NULLIF(:'sha', ''),
   NULLIF(:'detail', ''), :'host', to_timestamp(:'started_ms'::bigint / 1000.0), now(),
   NULLIF(:'offsite_key', ''), NULLIF(:'offsite_outcome', ''));
SQL
  then
    alert_ops BACKUP_RECORD_FAILED "${TENANT_SCHEMA:-whole-database} backup ran ($outcome) but its row could not be written to public.backup_runs -- has the 56.9 migration been applied?"
  fi
  return 0
}

on_exit() {
  rc=$?
  [ "$rc" -eq 0 ] && return 0
  # Stage 49.13.7: a run that stops part-way - a full disk is the usual cause -
  # leaves no plain dump behind (it must never sit on disk unencrypted, and
  # retention only prunes *.enc, so it would also hold the disk full for good)
  # and no half-written .enc or checksum that would pass for a backup.
  if [ -n "${dump:-}" ]; then rm -f -- "$dump"; fi
  if [ -n "${enc:-}" ] && [ -z "${enc_done:-}" ]; then rm -f -- "$enc" "$enc.sha256"; fi
  detail="exit code $rc"
  [ -n "$failed_stage" ] && detail="$detail during '$failed_stage' (line $failed_line)"
  # Say so when the disk is the reason, so the alert names the fix.
  free_kb="$(df -Pk "${BACKUP_DIR:-/opt/erp/backups}" 2>/dev/null | awk 'NR==2{print $4}')" || free_kb=""
  case "$free_kb" in
    ''|*[!0-9]*) ;;
    *) if [ "$free_kb" -lt 102400 ]; then
         detail="$detail; the disk under ${BACKUP_DIR:-/opt/erp/backups} is full (${free_kb} KB free) - partial files removed, nothing kept unencrypted"
       fi ;;
  esac
  record_run Failed "" "" "" "$detail" || true
  alert_ops BACKUP_FAILED "${TENANT_SCHEMA:-whole-database} backup FAILED -- $detail. See /var/log/erp-backup.log" || true
}
trap on_exit EXIT

# ---------------------------------------------------------------------------
# Off-box copy (Stage 75.1.4) - the dumps used to stay on the droplet, so
# losing the droplet lost every backup with it.
# ---------------------------------------------------------------------------
# Set in /etc/erp/erp.env to turn it on (any S3-compatible bucket; Cloudflare
# R2 is the plan - a private bucket, a token scoped to it, a 30-day lifecycle
# rule on <prefix>/database/ and <prefix>/tenant/ only, never on media/ -
# media_retention_check below says why, and checks it every night):
#   OFFSITE_S3_ENDPOINT           e.g. https://<account-id>.r2.cloudflarestorage.com
#   OFFSITE_S3_BUCKET             e.g. erp-backups
#   OFFSITE_S3_ACCESS_KEY_ID
#   OFFSITE_S3_SECRET_ACCESS_KEY
#   OFFSITE_S3_REGION             optional, "auto" (R2) by default
#   OFFSITE_S3_PREFIX             optional, this host's short name by default
# Uploads are signed by curl itself (--aws-sigv4, curl 7.75+) - no new tool.
# The key pair goes to curl on stdin, never on its command line, so it does
# not show in `ps`. Unset = no off-box copy, exactly as before.
offsite_enabled() {
  [ -n "${OFFSITE_S3_ENDPOINT:-}" ] && [ -n "${OFFSITE_S3_BUCKET:-}" ] \
    && [ -n "${OFFSITE_S3_ACCESS_KEY_ID:-}" ] && [ -n "${OFFSITE_S3_SECRET_ACCESS_KEY:-}" ]
}
offsite_prefix() {
  printf '%s' "${OFFSITE_S3_PREFIX:-$(hostname -s 2>/dev/null || echo erp)}"
}
# offsite_put LOCAL_FILE OBJECT_KEY
offsite_put() {
  printf 'user = "%s:%s"\n' "$OFFSITE_S3_ACCESS_KEY_ID" "$OFFSITE_S3_SECRET_ACCESS_KEY" \
    | curl -fsS -m 900 --retry 3 --retry-delay 5 -K - \
        --aws-sigv4 "aws:amz:${OFFSITE_S3_REGION:-auto}:s3" \
        -H "x-amz-content-sha256: UNSIGNED-PAYLOAD" \
        -T "$1" "${OFFSITE_S3_ENDPOINT%/}/$OFFSITE_S3_BUCKET/$2" >/dev/null
}

# media_sync (Stage 75.1.5): an upload-only copy of media_store - product
# images and attachments such as expense receipts and vendor invoice copies,
# in no backup before. MEDIA_MANIFEST lists, one
# "path<TAB>size<TAB>mtime" line each, the files already copied: a file goes
# up once, again only when its size or time changes, and nothing is ever
# deleted off-box (the bucket's lifecycle rule ages objects). Recorded as its
# own backup_runs row, scope 'media'.
#
# Encrypted (Stage 49.10.6a): each file leaves the box sealed with the
# database dump's key and cipher (openssl AES-256-CBC, PBKDF2, salted), as
# <prefix>/media/<path>.enc - someone holding the bucket reads nothing. No key,
# no copy. The key reaches openssl through its environment (-pass env:), not
# its command line, so the per-file runs never show it in `ps`. The manifest
# is media_manifest_enc.tsv: the files in the old media_manifest.tsv went up
# as plain files, so the first run after this change sends every file again,
# encrypted. deploy/restore_media.sh decrypts a downloaded copy.
media_sync() {
  folder_sync "${MEDIA_DIR:-/opt/erp/media_store}" "${MEDIA_MANIFEST:-$BACKUP_DIR/media_manifest_enc.tsv}" \
    media media media
}

# audit_archive_sync (406.5): the audit trail's archive files - rows past a
# year, moved out of the database by engines/audit_archive.go and kept 8 years
# - were in no backup. They go up the way media does, to
# <prefix>/audit-archives/, and so does the key that opens them when it is a
# file on this host (the server writes one when erp.env sets no
# AUDIT_ARCHIVE_KEY): a copy nobody can open is no copy. The key goes up sealed
# with the backup key, each night (it is 32 bytes), to <prefix>/keys/.
audit_archive_sync() {
  local kd=/opt/erp/.config/wholeops_erp; [ -d "$kd" ] || kd=/opt/erp/.config/custom_erp   # 480.2: the old key folder until the first build after the rename
  local key="${AUDIT_ARCHIVE_KEY_FILE:-$kd/audit_archive_key.local}" sealed rc=0
  folder_sync "${AUDIT_ARCHIVE_DIR:-/opt/erp/audit-archives}" \
    "${AUDIT_ARCHIVE_MANIFEST:-$BACKUP_DIR/audit_archive_manifest_enc.tsv}" \
    audit-archives audit_archive "audit archive" || rc=$?
  if [ "$rc" -ne 0 ] || [ ! -f "$key" ]; then
    return "$rc"
  fi
  sealed="$(mktemp)"
  if ! openssl enc -aes-256-cbc -pbkdf2 -salt -in "$key" -out "$sealed" -pass env:BACKUP_ENCRYPTION_KEY \
     || ! offsite_put "$sealed" "$(offsite_prefix)/keys/$(basename "$key").enc"; then
    alert_ops BACKUP_OFFSITE_FAILED "the audit archive key could not be copied off-box - the off-box audit archive copy cannot be opened without it"
  fi
  rm -f "$sealed"
  return 0
}

# folder_sync DIR MANIFEST NAME SCOPE LABEL - media_sync's copy of one folder:
# each new or changed file in DIR goes up sealed as <prefix>/NAME/<path>.enc,
# MANIFEST lists what went, and the run is one backup_runs row with scope SCOPE.
folder_sync() {
  local dir="$1" manifest="$2" name="$3" scope="$4" label="$5"
  local prefix sent=0 bytes=0 failed=0 current todo sealed line rel size outcome
  if [ -z "${BACKUP_ENCRYPTION_KEY:-}" ]; then
    RUN_SCOPE="$scope"
    record_run Failed "" "" "" "refused: no BACKUP_ENCRYPTION_KEY - $label never leaves the box unencrypted"
    RUN_SCOPE=""
    alert_ops BACKUP_OFFSITE_FAILED "$label copy refused: BACKUP_ENCRYPTION_KEY is not set"
    return 1
  fi
  export BACKUP_ENCRYPTION_KEY
  [ -d "$dir" ] || return 0
  prefix="$(offsite_prefix)"
  touch "$manifest"
  current="$(mktemp)"
  todo="$(mktemp)"
  sealed="$(mktemp)"
  # Guarded: under set -e a failure here would end the script after the
  # database backup was recorded, and the exit trap would then report the
  # database run as failed.
  if ! (cd "$dir" && find . -type f -printf '%P\t%s\t%T@\n') | LC_ALL=C sort > "$current" \
     || ! LC_ALL=C sort -u "$manifest" | LC_ALL=C comm -13 - "$current" > "$todo"; then
    rm -f "$current" "$todo" "$sealed"
    alert_ops BACKUP_OFFSITE_FAILED "$label copy: could not list $dir or read its manifest"
    return 0
  fi
  while IFS= read -r line; do
    rel="${line%%$'\t'*}"
    size="$(printf '%s' "$line" | cut -f2)"
    if openssl enc -aes-256-cbc -pbkdf2 -salt -in "$dir/$rel" -out "$sealed" -pass env:BACKUP_ENCRYPTION_KEY \
       && offsite_put "$sealed" "$prefix/$name/$rel.enc"; then
      printf '%s\n' "$line" >> "$manifest"
      sent=$((sent + 1))
      bytes=$((bytes + size))
    else
      failed=$((failed + 1))
    fi
  done < "$todo"
  rm -f "$current" "$todo" "$sealed"
  outcome=Success
  [ "$failed" -eq 0 ] || outcome=Failed
  RUN_SCOPE="$scope" OFFSITE_KEY="$prefix/$name/" OFFSITE_OUTCOME="$outcome"
  record_run "$outcome" "" "$bytes" "" "copied $sent new or changed file(s), $failed failed"
  RUN_SCOPE="" OFFSITE_KEY="" OFFSITE_OUTCOME=""
  if [ "$failed" -ne 0 ]; then
    alert_ops BACKUP_OFFSITE_FAILED "$label copy: $failed file(s) could not be uploaded off-box ($sent copied)"
  fi
  return 0
}

# media_retention_check (Stage 49.10.6c.1): media_sync is upload-only - a file
# that never changes goes up once - so a bucket lifecycle rule that expires
# objects under <prefix>/media/ deletes the only off-box copy of every
# unchanged image, receipt and invoice copy once it is older than the rule:
# the copy would hold only the last 30 days of uploads. The rule lives in the
# bucket, set by hand in the provider's console (docs/operations/backup-restore.md:
# scope the 30-day rule to <prefix>/database/ and <prefix>/tenant/). This reads
# the bucket's lifecycle rules - one signed, read-only GET - and alerts
# BACKUP_MEDIA_EXPIRES when an enabled expiry rule covers media/. Returns 0
# when media is safe, 1 when a rule expires it, 3 when the rules could not be
# read (logged, not alerted: a token limited to objects may not read bucket
# settings - check the console by hand then).
offsite_lifecycle_get() { # OUT_FILE - prints the HTTP status
  printf 'user = "%s:%s"\n' "$OFFSITE_S3_ACCESS_KEY_ID" "$OFFSITE_S3_SECRET_ACCESS_KEY" \
    | curl -sS -m 60 -K - \
        --aws-sigv4 "aws:amz:${OFFSITE_S3_REGION:-auto}:s3" \
        -H "x-amz-content-sha256: UNSIGNED-PAYLOAD" \
        -o "$1" -w '%{http_code}' "${OFFSITE_S3_ENDPOINT%/}/$OFFSITE_S3_BUCKET?lifecycle"
}
media_retention_check() {
  local media archives body code="" rules line rule_prefix expiry days when id covers hits=""
  media="$(offsite_prefix)/media/"
  archives="$(offsite_prefix)/audit-archives/" # 406.5: also goes up once
  body="$(mktemp)"
  code="$(offsite_lifecycle_get "$body" 2>/dev/null)" || true
  # A 404 is "no rule" only when the bucket says so - not a missing bucket.
  if [ "$code" = 404 ] && ! grep -q NoSuchLifecycleConfiguration "$body" 2>/dev/null; then
    code="404, $(sed -n 's#.*<Code>\([^<]*\)</Code>.*#\1#p;T;q' "$body" 2>/dev/null || true)"
  fi
  case "$code" in
    200) ;;
    404)
      rm -f "$body"
      echo "media retention: the bucket has no lifecycle rule - nothing in it expires, media included"
      return 0
      ;;
    *)
      rm -f "$body"
      echo "[WARN] media retention: could not read the bucket's lifecycle rules (HTTP ${code:-none}) - check by hand that no expiry rule covers $media (docs/operations/backup-restore.md)" >&2
      return 3
      ;;
  esac
  # One <Rule> per line. A rule deletes media when it is enabled, expires
  # current objects (Days or Date - not only delete markers, not a transition)
  # and its prefix - none, empty, or a parent of media/ - covers media/. A rule
  # filtered by tag passes media by: media objects carry no tags.
  rules="$(tr -d '\r\n' < "$body" | sed -e 's#<Rule>#\n<Rule>#g')"
  rm -f "$body"
  while IFS= read -r line; do
    case "$line" in "<Rule>"*) ;; *) continue ;; esac
    line="${line%%</Rule>*}"
    case "$line" in *"<Status>Enabled</Status>"*) ;; *) continue ;; esac
    case "$line" in *"<Expiration>"*) ;; *) continue ;; esac
    case "$line" in *"<Tag>"*) continue ;; esac
    expiry="${line#*<Expiration>}"
    expiry="${expiry%%</Expiration>*}"
    case "$expiry" in *"<Days>"*|*"<Date>"*) ;; *) continue ;; esac
    rule_prefix="$(printf '%s' "$line" | sed -n 's#.*<Prefix>\([^<]*\)</Prefix>.*#\1#p')"
    covers=""
    case "$media" in "$rule_prefix"*) covers="media" ;; esac
    case "$archives" in "$rule_prefix"*) covers="${covers}${covers:+ and }audit archives" ;; esac
    [ -n "$covers" ] || continue
    days="$(printf '%s' "$expiry" | sed -n 's#.*<Days>\([0-9]*\)</Days>.*#\1#p')"
    id="$(printf '%s' "$line" | sed -n 's#.*<ID>\([^<]*\)</ID>.*#\1#p')"
    when="on a set date"
    if [ -n "$days" ]; then when="after $days days"; fi
    hits="$hits${hits:+; }rule '${id:-unnamed}' (prefix '${rule_prefix}', $when, covers $covers)"
  done <<< "$rules"
  if [ -n "$hits" ]; then
    alert_ops BACKUP_MEDIA_EXPIRES "the bucket deletes the media or audit archive copy: $hits. Those files go up once, so an unchanged file loses its only off-box copy - scope the rule to $(offsite_prefix)/database/ and $(offsite_prefix)/tenant/ (docs/operations/backup-restore.md)"
    return 1
  fi
  echo "media retention: no expiry rule covers $media or $archives"
  return 0
}

TENANT_SCHEMA="${TENANT_SCHEMA:-}"
check_media_retention=""
while [ $# -gt 0 ]; do
  case "$1" in
    --tenant)
      TENANT_SCHEMA="${2:?--tenant needs a schema name, e.g. tenant_acme}"
      shift 2
      ;;
    --tenant=*)
      TENANT_SCHEMA="${1#--tenant=}"
      shift
      ;;
    --check-media-retention)
      check_media_retention=1
      shift
      ;;
    *)
      echo "unknown argument: $1" >&2
      echo "usage: backup.sh [--tenant <schema>] [--check-media-retention]" >&2
      exit 2
      ;;
  esac
done

# --check-media-retention (49.10.6c.1): only the bucket's lifecycle check - no
# dump, no upload, no run record. Run it after changing the rule.
if [ -n "$check_media_retention" ]; then
  trap - EXIT
  if ! offsite_enabled; then
    echo "no off-box bucket is set (OFFSITE_S3_* in /etc/erp/erp.env)" >&2
    exit 2
  fi
  rc=0
  media_retention_check || rc=$?
  exit "$rc"
fi

: "${DATABASE_URL:?set DATABASE_URL (source /etc/erp/erp.env)}"
: "${BACKUP_ENCRYPTION_KEY:?set BACKUP_ENCRYPTION_KEY in /etc/erp/erp.env}"

BACKUP_DIR="${BACKUP_DIR:-/opt/erp/backups}"
RETAIN_DAYS="${RETAIN_DAYS:-14}"
mkdir -p "$BACKUP_DIR"

ts="$(date -u +%Y%m%dT%H%M%SZ)"

if [ -n "$TENANT_SCHEMA" ]; then
  # Guard the schema name before it reaches pg_dump. Two separate reasons:
  # a typo would otherwise produce a silently EMPTY dump (pg_dump does not
  # fail on a schema that matches nothing), and restricting the pattern keeps
  # anything shell-special out of the argument entirely.
  case "$TENANT_SCHEMA" in
    tenant_[a-zA-Z0-9_]*) ;;
    *)
      echo "refusing to export '$TENANT_SCHEMA': tenant schemas are named tenant_<something>" >&2
      exit 2
      ;;
  esac
  exists="$(psql -tAc "SELECT 1 FROM information_schema.schemata WHERE schema_name = '$TENANT_SCHEMA'" "$DATABASE_URL")"
  if [ "$exists" != "1" ]; then
    echo "refusing to export '$TENANT_SCHEMA': no such schema in this database" >&2
    exit 2
  fi
  dump="$BACKUP_DIR/${TENANT_SCHEMA}_$ts.dump"
else
  dump="$BACKUP_DIR/wholeops_erp_$ts.dump"
fi
enc="$dump.enc"

if [ -n "$TENANT_SCHEMA" ]; then
  pg_dump --schema="$TENANT_SCHEMA" -F c -f "$dump" "$DATABASE_URL"
else
  pg_dump -F c -f "$dump" "$DATABASE_URL"
fi
# env:, not pass: - an argument is visible to every user in the process list.
export BACKUP_ENCRYPTION_KEY
openssl enc -aes-256-cbc -pbkdf2 -salt -in "$dump" -out "$enc" -pass env:BACKUP_ENCRYPTION_KEY
rm -f "$dump"
sha256sum "$enc" > "$enc.sha256"
enc_done=1 # 49.13.7: from here a failed run keeps the finished, checksummed backup

# Retention: drop encrypted backups (and their sidecars) older than
# RETAIN_DAYS. Scoped by filename prefix so a one-off tenant export never
# ages out the nightly whole-database backups, and vice versa.
if [ -n "$TENANT_SCHEMA" ]; then
  prune_glob="${TENANT_SCHEMA}_*"
else
  prune_glob='wholeops_erp_*'
  find "$BACKUP_DIR" \( -name 'custom_erp_*.enc' -o -name 'custom_erp_*.enc.sha256' \) -mtime +"$RETAIN_DAYS" -delete   # 480.3: dumps named before the rename
fi
find "$BACKUP_DIR" -name "$prune_glob.enc" -mtime +"$RETAIN_DAYS" -delete
find "$BACKUP_DIR" -name "$prune_glob.enc.sha256" -mtime +"$RETAIN_DAYS" -delete

# Off-box copy of the dump and its checksum (Stage 75.1.4). A failed upload
# does not fail the backup - the local copy is good - but it is alerted and
# recorded, and the server's monitor alerts when no off-box copy is fresh.
if offsite_enabled; then
  kind=database
  [ -n "$TENANT_SCHEMA" ] && kind=tenant
  OFFSITE_KEY="$(offsite_prefix)/$kind/$(basename "$enc")"
  if offsite_put "$enc" "$OFFSITE_KEY" && offsite_put "$enc.sha256" "$OFFSITE_KEY.sha256"; then
    OFFSITE_OUTCOME=Success
  else
    OFFSITE_OUTCOME=Failed
    alert_ops BACKUP_OFFSITE_FAILED "${TENANT_SCHEMA:-whole-database} backup completed locally but could not be copied off-box"
  fi
fi

# sha256sum prefixes the hash with "\" when the file name needed escaping.
enc_sha="$(cut -d' ' -f1 "$enc.sha256")"
record_run Success "$(basename "$enc")" "$(wc -c < "$enc" | tr -d ' ')" "${enc_sha#\\}"
echo "backup complete: $enc${OFFSITE_OUTCOME:+ (off-box: $OFFSITE_OUTCOME)}"

# The nightly whole-database run also brings the media copy up to date. A
# refused media copy is recorded and alerted by media_sync itself; it must not
# turn the database run, already recorded as a success, into a failure.
if offsite_enabled && [ -z "$TENANT_SCHEMA" ]; then
  media_sync || true
  # 406.5: and the audit trail's archive files, with their key.
  audit_archive_sync || true
  # 49.10.6c.1: and says when the bucket would delete that copy.
  media_retention_check || true
fi
