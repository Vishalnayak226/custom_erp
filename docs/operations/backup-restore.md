---
doc_id: DOC-C732315BC0
title: Backup and restore runbook
type: procedure
status: draft
owner: operations-owner
approvers: [documentation-maintainer, operations-owner]
audience: [maintainers, operations-owner]
applies_to: source documentation; scoped release acceptance required
authority: canonical
confidentiality: internal
last_verified: 2026-11-27
review_by: 2027-02-25
supersedes: none
superseded_by: none
verification_scope: metadata and lifecycle classification; domain acceptance pending
---

# Backup and restore runbook

`manage.ps1 backup` creates a PostgreSQL custom-format dump for every configured environment whose database currently exists (`dev`, `test`, and `live`), then **encrypts it with AES-256** (`.dump.enc`) and writes a SHA-256 sidecar over the encrypted file. It reports a clear skip for an environment that has not been provisioned yet. Files are written beneath the ignored `backups/<environment>/` directory. Keep backups for at least 30 days, with a monthly copy stored off the machine.

**Encryption key** (Stage 12.2, 2026-07-20): resolved the same way `engines/auth.go` resolves `JWT_SECRET` — `BACKUP_ENCRYPTION_KEY` env var if set (hashed to 32 bytes via SHA-256), otherwise a random 32-byte key is generated once and persisted to `%USERPROFILE%\.erp-backup-key` (outside the repo, never git-tracked). Back that key file up separately from the backups themselves — losing it makes every encrypted backup unrecoverable. Uses .NET's built-in `System.Security.Cryptography` (AES), no new dependency. Older plaintext `.dump` files created before this change still restore directly; nothing needs migrating.

Restore is intentionally destructive and environment-specific:

```powershell
.\manage.ps1 stop -Env test
.\manage.ps1 restore -Env test -File .\backups\test\wholeops_erp_test_YYYYMMDDTHHMMSSZ.dump.enc
```

The command refuses to restore while the target ERP server is listening and requires the exact confirmation `RESTORE <environment>`. A `.enc` file is transparently decrypted to a temp file, restored via `pg_restore --clean --if-exists --no-owner`, then the temp file is deleted; start the environment only after the command reports success.

For a documented, non-interactive restore, pass that same exact value explicitly rather than bypassing confirmation:

```powershell
.\manage.ps1 restore -Env test -File .\backups\dev\wholeops_erp_YYYYMMDDTHHMMSSZ.dump.enc -ConfirmRestore "RESTORE test"
```

## Automated monthly restore drill

`.\manage.ps1 restore-drill` (Stage 12.2, 2026-07-20) is the "perform a restore drill monthly" instruction turned into a real, scriptable action: it always restores the **newest dev backup** into `test` (stopping `test`'s ERP server first if it's running), runs the same sanity checks the first manual drill used (`public.tenants` / `tenant_default.doctype_meta` row counts), and appends a result line to [`restore-drill-log.md`](restore-drill-log.md) — pass or fail, with the failure reason if it didn't. It refuses to ever target `live`. On failure it also pings `OPS_ALERT_WEBHOOK_URL` the same way a failed `backup` does.

## Registering the schedule

`.\manage.ps1 register-schedule` registers two Windows Scheduled Tasks via `schtasks.exe` — `ERP-DailyBackup` (daily, 02:00) and `ERP-MonthlyRestoreDrill` (1st of the month, 03:00) — turning the recipe below into one command. Run it once per machine (idempotent — re-running just overwrites the existing task definitions). Verify with `schtasks /Query /TN ERP-DailyBackup` or `taskschd.msc`.

Equivalent manual recipe, if you'd rather create the tasks by hand: a task running as the account owning the portable PostgreSQL installation, with **Start in** set to the repository root and this invocation:

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "$env:ERP_REPO_ROOT/manage.ps1" backup
```

Review the task result and the newest `.dump.enc`/`.sha256` sidecars after every run.

## The self-hosted Linux box (production)

Everything above is the Windows dev/test/live stack. The production droplet is a different machine with different tooling, and until **2026-08-07** it had **no scheduled backup at all** — `deploy/backup.sh` documented its own cron line in a header comment that nobody ever ran, which is exactly how `/opt/erp/backups` was found empty on 2026-08-04. Writing `install_backup_cron.sh` on 2026-08-05 did not change that; the script existed in the repo but was never run on the box, and was not even shipped to it (`deploy.ps1` sends the binary and `public/`, not `deploy/`). **The nightly cron was finally installed and verified on 2026-08-07** — see the run notes below.

Install it with the script, not by hand:

```bash
sudo bash /opt/erp/deploy/install_backup_cron.sh
```

It is idempotent (a marker comment identifies its own crontab line, so re-running replaces that line and never touches other jobs), it preflights the things that actually fail — missing `/etc/erp/erp.env`, missing `DATABASE_URL` or `BACKUP_ENCRYPTION_KEY`, missing `pg_dump`/`openssl`, missing `erp` user — and it **runs one backup immediately**, because a cron line existing is not evidence that a backup works.

**Retention is 14 days, on-box only** (decision taken 2026-08-05). Override with `RETAIN_DAYS=` if that changes. Until Stage 75.1 there was no off-box copy, so losing the droplet lost the backups with it.

### Off-box copy (Stage 75.1.4-75.1.6)

`deploy/backup.sh` copies every encrypted dump and its `.sha256` to an S3-compatible bucket (Cloudflare R2 is the plan) as soon as these are set in `/etc/erp/erp.env`; with them unset it behaves exactly as before:

| Variable | Value |
|---|---|
| `OFFSITE_S3_ENDPOINT` | `https://<account-id>.r2.cloudflarestorage.com` |
| `OFFSITE_S3_BUCKET` | the private bucket, e.g. `erp-backups` |
| `OFFSITE_S3_ACCESS_KEY_ID` / `OFFSITE_S3_SECRET_ACCESS_KEY` | an API token scoped to that bucket only |
| `OFFSITE_S3_REGION` | optional, `auto` (R2) by default |
| `OFFSITE_S3_PREFIX` | optional, the host's short name by default |

- **What goes up:** `<prefix>/database/wholeops_erp_<ts>.dump.enc` (+ `.sha256`) each night; a tenant export goes under `<prefix>/tenant/`. The nightly also copies new or changed files under `/opt/erp/media_store` (product images, expense receipts, vendor invoice copies) to `<prefix>/media/<path>.enc` — upload-only, driven by `media_manifest_enc.tsv` in the backup folder (a file goes up once, again only if its size or time changes; nothing is deleted off-box). It copies the audit archive the same way (406.5): new files under `/opt/erp/audit-archives` go to `<prefix>/audit-archives/<path>.enc` (manifest `audit_archive_manifest_enc.tsv`, run scope `audit_archive`), and after a good copy the archive's key `/opt/erp/.config/wholeops_erp/audit_archive_key.local` goes to `<prefix>/keys/audit_archive_key.local.enc`, sealed with the dump's key. Give the bucket a **30-day lifecycle rule on `<prefix>/database/` and `<prefix>/tenant/` only** (and an object lock if offered) — that is the off-box retention for dumps. **Never let a lifecycle rule cover `<prefix>/media/`, `<prefix>/audit-archives/` or `<prefix>/keys/`** (see below).
- **Keep media out of the lifecycle rule (Stage 49.10.6c.1).** A media file goes up once and is never re-sent while it is unchanged, so a rule that expires everything after 30 days deletes the only off-box copy of every image, receipt and invoice copy older than that — the bucket would hold just the last month of uploads. The rule is set by hand in the provider's console, never by a script. In Cloudflare R2: **R2 → the bucket → Settings → Object lifecycle rules → Add rule**; name it `database-30d`, scope it to the prefix `<prefix>/database/` (not the whole bucket), have it delete objects after 30 days, save; add `tenant-30d` the same way for `<prefix>/tenant/`; then edit or delete any rule that applies to **all objects** (no prefix) or to `<prefix>/` — the default *Abort incomplete multipart uploads* rule may stay. Other providers have the same setting under *Lifecycle* (a rule with a prefix filter). Then check it from the server: `cd /opt/erp && set -a && . /etc/erp/erp.env && set +a && sudo -u erp -E bash deploy/backup.sh --check-media-retention` reads the bucket's rules (one read-only request; nothing dumped, uploaded or recorded) and answers `no expiry rule covers <prefix>/media/ or <prefix>/audit-archives/` (exit 0), names the rule that would delete media or the audit archive copy and its age (exit 1), or says it could not read the rules (exit 3 — a token limited to objects may not read bucket settings; check the console by hand then). The nightly runs the same check after the media copy and alerts **`BACKUP_MEDIA_EXPIRES`** while a rule covers media.
- **Media is encrypted too (Stage 49.10.6a).** Each file is sealed before it leaves, with the dump's key and cipher (`BACKUP_ENCRYPTION_KEY`, openssl AES-256-CBC, PBKDF2, salted); without the key the media copy is refused, recorded as a failed `media` run and alerted (`BACKUP_OFFSITE_FAILED`). Until this change media went up as plain files: the first nightly after the release sends every file again, encrypted, under the new manifest. Then delete the old plain objects — everything under `<prefix>/media/` whose name does not end in `.enc` — by hand: with media kept out of the lifecycle rule (49.10.6c.1) nothing ages them out.
- **No new tool:** curl signs the requests itself (`--aws-sigv4`, curl 7.75+). The key pair is handed to curl on stdin, so it never appears in `ps`.
- **What is recorded:** each run's `public.backup_runs` row carries `offsite_key` and `offsite_outcome` (`Success` / `Failed`, empty when no bucket is set); the media copy is its own row, scope `media`. Needs `db/migrations/migrations_stage75_1_offsite_backup.sql`.
- **Alerts:** a failed upload → `BACKUP_OFFSITE_FAILED` (the local backup still completed); no successful off-box copy of a whole-database run for 26 h → `BACKUP_OFFSITE_STALE` (`incident-runbook.md`, trigger 3); a lifecycle rule that would delete the media copy → `BACKUP_MEDIA_EXPIRES` (49.10.6c.1).
- **A full disk (Stage 49.13.7).** A backup that runs out of room part-way stops as a failed run (`BACKUP_FAILED`, recorded in `public.backup_runs`) whose message names the step and, when the backup folder's disk has under 100 MB free, says `the disk under /opt/erp/backups is full`. It removes what it had half-written: the plain dump (it never stays on disk unencrypted, and on-box retention only prunes `*.enc`) and an unfinished `.enc` or checksum, so nothing left behind passes for a backup. Nothing is retried in a loop; free space (`Cleanup.cmd`, or `deploy/server_cleanup.sh`) and run the backup again, or let the next nightly run. An upload into the app on a full disk is refused the same way — "the server's disk is full - the file was not saved" — with no half-written file and no record.
- **Remember `deploy.ps1` does not ship `deploy/`** — copy the new `backup.sh` to `/opt/erp/deploy/` by hand after the release that brings it.
- **Keep the backup key off the droplet too** — a copy of `BACKUP_ENCRYPTION_KEY` in a password manager. The bucket holds encrypted dumps; without the key they cannot be restored.
- **Restore from the bucket alone** (the drill to record below, 75.1.7): download the dump and its `.sha256`, `sha256sum -c`, then decrypt and `pg_restore` into a scratch database exactly as for an on-box file.
- **Restore the media files:** download the `<prefix>/media/` folder from the bucket to the box (somewhere the `erp` user can read, e.g. `/tmp/media-download`), then:

  ```bash
  sudo -u erp /bin/bash -c 'set -a; . /etc/erp/erp.env; set +a; \
    bash /opt/erp/deploy/restore_media.sh /tmp/media-download /opt/erp/media_store'
  ```

  It decrypts every `*.enc` file to the same path without `.enc`, leaves a file already there alone (so it can be re-run), skips old plain objects, and names any file that does not decrypt — a wrong key restores nothing. It ends with `media restore: N restored, N already present, N failed` and exits non-zero if any failed. Every deploy ships the script to `/opt/erp/deploy/`.
- **Restore the audit archive (406.5)** the same way: download `<prefix>/audit-archives/` and `<prefix>/keys/`, then run `restore_media.sh /tmp/archive-download /opt/erp/audit-archives` and `restore_media.sh /tmp/keys-download /opt/erp/.config/wholeops_erp` as the `erp` user. Restore the key before the server reads an archive: without it every archived file fails its check, and a new key would be generated that opens none of them.

### Point-in-time recovery (item 290.2)

The nightly dump brings the database back as it was at 02:00. Point-in-time recovery (PITR) brings it back as it was at **any minute** since the older of the two kept base backups (one to two weeks). A bad import at 14:05 goes back to 14:04, not to last night.

**How it works.**

- Postgres hands each finished WAL segment, its log of every change, to `deploy/pitr.sh`. A quiet hour still closes one every 5 minutes.
- The script seals each segment with the dump's key and cipher and keeps it in `/var/lib/erp-pitr/wal`.
- Every Sunday at 01:30 it takes a base backup, a copy of the whole cluster, into `/var/lib/erp-pitr/base`.
- The newest two base backups are kept. Archived segments older than the older one are removed.
- With `OFFSITE_S3_*` set, a job every 5 minutes copies new files to `<prefix>/pitr/wal/` and `<prefix>/pitr/base/`. Add a **30-day lifecycle rule on `<prefix>/pitr/`** in the bucket, the same way as for `<prefix>/database/`.
- A restore never touches the live database. It unpacks a base backup into a new folder, replays the archive up to the minute asked for, and starts that copy on its own port. You take what you need from the copy.

**Turn it on**, once per box. Postgres must run on the same box, version 13 or newer. It restarts Postgres once (a few seconds; the app reconnects), so run it in a quiet hour:

```bash
sudo bash /opt/erp/deploy/install_pitr.sh
```

The installer does the following:

1. Checks the key and Postgres.
2. Creates the folders.
3. Copies the script to `/usr/local/lib/erp-pitr/`, outside `/opt/erp`, which deploys rewrite while Postgres runs.
4. Writes `/etc/erp/pitr.env`, which holds the key and bucket and is readable by root and postgres only.
5. Sets `archive_mode`, `archive_command` and `archive_timeout = 5min`.
6. Restarts Postgres only if a setting needs it.
7. Installs two cron lines for postgres.
8. Proves it works by archiving one segment and taking the first base backup.

It ends with `PITR-ON`.

- **Every deploy** runs it with `--refresh`: a new `pitr.sh`, the key and the cron lines. It never restarts anything and does nothing on a box where PITR is off.
- **After changing the key or the bucket** in `/etc/erp/erp.env`, deploy or run `--refresh`. Then take a base backup at once: `sudo -u postgres /usr/local/lib/erp-pitr/pitr.sh base`. Files sealed before the change still need the old key until they age out.
- **`--off`** turns archiving off (one restart) and keeps the files.

**Check it:** `cd / && sudo -u postgres /usr/local/lib/erp-pitr/pitr.sh status`. It shows:

- archiving on or off;
- the last archived segment and any failure;
- the base backups kept;
- the window you can go back to;
- the size on disk;
- how many files are copied off-box.

The archive holds the changes since the older base backup plus two base backups, each about the compressed size of the database.

**Restore to a minute.** Run it as postgres. Give the time with its zone, as it reads on a clock:

```bash
cd / && sudo -u postgres /usr/local/lib/erp-pitr/pitr.sh restore \
  --to "2026-11-27 14:04 +05:30" --into /var/lib/erp-pitr/restore-1127 --port 5499
```

- It picks the newest base backup taken before that minute.
- It refuses a folder that is not empty and a port already in use.
- It replays the archive and prints where it stopped and how to reach the copy.
- The folder needs room for the whole database.

Then take what you need, usually one client's schema:

```bash
sudo -u postgres /usr/lib/postgresql/<N>/bin/pg_dump -h localhost -p 5499 -d <database> -n <tenant schema> -Fc -f /tmp/<tenant>-1404.dump
```

Load it into a scratch database first, never straight over a live schema (see *Exporting a single tenant* below). Then stop the copy with the `pg_ctl ... stop` line the restore printed, and delete its folder.

- **A minute in the first few minutes of a base backup** cannot be reached from that backup. Postgres stops with "before consistent recovery point". Run the restore again with `--base <the older base backup>`.
- **The box is lost:**
  1. Download `<prefix>/pitr/` from the bucket into a folder. It holds `wal/` and `base/`.
  2. On any machine with the same Postgres major version, run `read -rs BACKUP_ENCRYPTION_KEY; export BACKUP_ENCRYPTION_KEY`.
  3. Run `PG_BIN=/usr/lib/postgresql/<N>/bin bash pitr.sh restore --from <folder> --to ... --into ...`.
- Only the default tablespace is supported. This server has no other.

**Alerts:**

| Alert | Raised by | When |
|---|---|---|
| `BACKUP_WAL_ARCHIVE_FAILED` | the script, and the server's hourly monitor | Archiving is failing. The monitor reads `pg_stat_archiver`, so it also catches a script that cannot run at all. While archiving fails, Postgres keeps every segment in its own `pg_wal`, so the disk fills. Fix it the same day. |
| `BACKUP_PITR_BASE_FAILED` | the script | The weekly base backup failed. |
| `BACKUP_PITR_STALE` | the server | Base backups are recorded but none succeeded in the last 8 days. |
| `BACKUP_PITR_OFFSITE_FAILED` | the script | Copying to the bucket failed. It retries every 5 minutes. |

The script alerts at most once an hour per kind of failure. Each base backup is a `public.backup_runs` row with scope `pitr`. Drill: [`restore-drill-log.md`](restore-drill-log.md), 2026-11-27.

### Backup threat model (Stage 49.13.4)

The question is not "did the backup run" but "who could destroy or alter both production and every usable backup". Read 2026-10-26 from `deploy/backup.sh`, the monitors in `engines/alerting.go` and the restore drill.

| Threat | What protects the backups today | Gap (owner's action) |
|---|---|---|
| Disk or droplet lost | nightly encrypted dump; off-box copy to the bucket when `OFFSITE_S3_*` is set; `BACKUP_OFFSITE_STALE` after 26 h | the off-box copy runs only once the bucket variables are set on each host |
| A mistake found hours later (bad import, wrong bulk edit) | the nightly dump, which loses the day's work since 02:00; point-in-time recovery to the minute before, once it is on (item 290.2) | PITR is built but must be turned on: `install_pitr.sh` on each host |
| Someone with root on the ERP host | the dumps are encrypted, but the key is in `/etc/erp/erp.env` on the same host, and local files can be deleted | **make the off-box copy immutable**: a bucket lock (retention) rule so no object can be deleted or overwritten for 35 days; with that, a host compromise cannot reach the backups of the last month |
| Backup credential reused to destroy | the bucket token is scoped to one bucket; curl only uploads | the token can still delete; the bucket lock above is what stops it. Database backup and runtime use one role (risk R-07) |
| Restore credential misuse | restores and the drill use a separate admin connection (`DRILL_ADMIN_URL`), never the app role | - |
| Key lost | the dump cannot be restored without `BACKUP_ENCRYPTION_KEY` | keep a copy of `BACKUP_ENCRYPTION_KEY` **and `AUDIT_SIGNING_KEY`** in a password manager, off the host: without the second, a restored audit trail cannot be verified (`-verify-restore` says so) |
| Silent failure | failed run alert; no fresh whole-database run in 36 h alerts (and is a boot finding in production); size, duration and sha256 recorded per run in `public.backup_runs` | set `OPS_ALERT_WEBHOOK_URL`, or alerts stay in the server log |
| Corrupt or tampered dump | sha256 sidecar checked before restore; the restore drill now also proves ledgers balance and audit evidence verifies (`erp-server -verify-restore`, 49.13.5) | run the drill monthly; the last logged drill is 2026-08-07 (see the security scorecard) |
| Retention and legal hold | local dumps are kept `RETAIN_DAYS`; a client under legal hold cannot be purged (`SetTenantLegalHold`) | local pruning does not look at legal hold, and the bucket's own lifecycle rule is the owner's to set; while a hold is on, keep the relevant dumps by hand |

**Minimum safe set** (in order): bucket variables on both hosts → bucket lock 35 days → both keys in a password manager → alert webhook → one timed restore from the bucket alone, recorded below (this also gives the RTO the availability model asks for).

### Why the cron line sources the env file with `set -a`

The installed line is:

```
0 2 * * * /bin/bash -c 'set -a; . /etc/erp/erp.env; set +a; RETAIN_DAYS=14 BACKUP_DIR=/opt/erp/backups /opt/erp/deploy/backup.sh' >> /var/log/erp-backup.log 2>&1
```

`set -a` is load-bearing. `/etc/erp/erp.env` holds bare `KEY=value` lines with no `export`, and it **must** stay that way because systemd reads the same file via `EnvironmentFile=`, which rejects an `export ` prefix — so "just add `export`" would fix cron by breaking `erp.service`. Without `set -a`, `source`ing the file sets `DATABASE_URL` as a *shell* variable, `backup.sh` runs as a **child process** and never inherits it, and the job dies on `set DATABASE_URL (source /etc/erp/erp.env)`. The original cron line in `backup.sh`'s header comment had exactly this bug; it was caught on 2026-08-07 only because the installer runs a real backup instead of trusting the crontab entry. Had the header comment been pasted in by hand as originally intended, the job would have failed silently at 02:00 every night, into a log nobody reads.

### Checking that the nightly backup is actually running

`hypercare-plan.md`'s "two consecutive failed nightly backups" rollback trigger depends on someone looking. Nothing alerts on failure yet (that needs 20.2's webhook), so this is a manual check:

```bash
ssh root@<box> 'ls -lt /opt/erp/backups/wholeops_erp_*.dump.enc | head -3; tail -20 /var/log/erp-backup.log'
```

A healthy box shows a `wholeops_erp_<yesterday>T02*.dump.enc` at the top and a matching `backup complete:` line in the log. **An empty or stale log is itself the alarm** — a successful run appends one line per night, so no new line means the job did not run at all, which is a different failure from a run that errored.

**Since Stage 56.9 every run also writes a row to `public.backup_runs`** (scope `database` or `tenant`, outcome `Success`/`Failed`, file name, size, duration, sha256, host). The server's hourly monitor reads the newest successful `database` row — not the backup folder — so it works even where the app and the backup job do not share a disk. Check it directly with:

```bash
psql "$DATABASE_URL" -c "SELECT finished_at, scope, outcome, file_name, size_bytes, duration_ms FROM public.backup_runs ORDER BY finished_at DESC LIMIT 5"
```

A run whose row could not be written (for example, the 56.9 migration not yet applied) still keeps its backup and posts a `BACKUP_RECORD_FAILED` alert; the monitor then sees no fresh row and reports the backup as stale. `deploy.ps1` re-ships `deploy/backup.sh` on every deploy, so the box never runs a pre-56.9 copy that records nothing.

Prove a backup actually restores:

This is the Linux counterpart of `manage.ps1 restore-drill`, which only ever existed on the Windows dev machine. It verifies the sha256 sidecar, restores the newest whole-database backup into a **throwaway** database, compares row counts against live, runs `erp-server -verify-restore` on the copy, and drops the scratch database. Row counts alone are not a verified recovery (483.8): with no `erp-server` at `$ERP_BIN` (default `/opt/erp/erp-server`), or a verifier that fails or does not know `-verify-restore`, the drill records **fail**. It never changes live data: it adds one row with its result to `public.ops_run_log`, which **Settings → System Status** and the go-live backup line read (330.1).

The invocation this file used to give — `sudo -u erp /bin/bash -c 'source /etc/erp/erp.env && restore_drill.sh'` — **cannot work on production and never could.** The `erp` role is correctly least-privileged (`rolcreatedb=false`, `rolsuper=false`), so it cannot create the scratch database, and the drill dies on `permission denied to create database` before restoring anything. Granting `erp` CREATEDB would weaken the running system in order to test a backup. Use the `DRILL_ADMIN_URL` override instead, with the newest backup staged where the `postgres` user can read it (`/opt/erp` is `drwxr-x--- erp:erp`, which `postgres` cannot traverse):

Run it as `root` (this is the run that passed on 2026-12-01):

```bash
STAGE=/var/lib/postgresql/drill_stage
KEYDIR=/var/lib/postgresql/.config/wholeops_erp
MARK=$(mktemp); touch "$MARK"; sleep 1
rm -rf "$STAGE"; mkdir -p "$STAGE"
cp /opt/erp/backups/$(ls -t /opt/erp/backups/wholeops_erp_*.dump.enc | head -1 | xargs basename)* "$STAGE"/
cp /opt/erp/deploy/restore_drill.sh /opt/erp/erp-server "$STAGE"/
sed -i -E 's#[^ ]*/([^/ ]+\.dump\.enc)$#\1#' "$STAGE"/*.sha256   # absolute -> bare filename
chown -R postgres:postgres "$STAGE"

set -a; . /etc/erp/erp.env; set +a
cd "$STAGE"
sudo -E -u postgres env HOME=/var/lib/postgresql \
  BACKUP_DIR="$STAGE" \
  ERP_BIN="$STAGE/erp-server" \
  DRILL_EVIDENCE_FILE="$STAGE/restore-drill-evidence.json" \
  DRILL_ADMIN_URL='postgresql://postgres@/postgres?host=/var/run/postgresql' \
  bash "$STAGE/restore_drill.sh"

install -o erp -g erp -m 0640 "$STAGE/restore-drill-evidence.json" /opt/erp/backups/restore-drill-evidence.json
find "$KEYDIR" -maxdepth 1 -type f -newer "$MARK" -print -delete   # throwaway keys -verify-restore made
rm -rf "$STAGE" "$MARK"; cd /
```

Each step is there for a reason:

- **The script and `erp-server` are staged too.** `postgres` cannot read anything under `/opt/erp`.
- **`sudo -E`** passes the whole of `erp.env`. Without it `-verify-restore` never sees `AUDIT_SIGNING_KEY` and reports every signed audit row as failed.
- **`cd "$STAGE"`** (and `cd /` inside the script since ask 380): `sudo` keeps root's `/root` as the working directory, which `postgres` cannot enter, and the drill stopped with no message.
- **The evidence is copied back** to `/opt/erp/backups/`, where the Deploy click reads it.
- **`-verify-restore` creates the key files it expects** under `postgres`'s home. They are throwaway, so they are removed.

The sidecar rewrite matters: `sha256sum -c` resolves the path recorded *inside* the file, not the one it is handed, so a staged copy fails its own checksum with a misleading "the backup file is corrupted". The staging dance is a workaround, not a design — the proper fix is for the script to run as `root` and shell out to `sudo -u postgres psql` for the create/drop/restore. See `restore-drill-log.md` (2026-08-07) for the full account.

## Exporting a single tenant

Every tenant's data lives in its own `tenant_*` schema, so one tenant can be exported without touching anyone else's rows — for offboarding, for handing a customer their data, or for a scoped copy before a risky data fix.

```bash
TENANT_SCHEMA=tenant_acme /opt/erp/deploy/backup.sh      # or: backup.sh --tenant tenant_acme
```

```powershell
.\manage.ps1 export-tenant -TenantSchema tenant_acme      # Windows/dev, same encryption + sidecar
```

Both refuse a schema name that does not match `tenant_<something>` **and** one that does not actually exist — `pg_dump --schema` does not fail on a schema matching nothing, it silently produces an empty dump, which is a far worse outcome than an error. Retention pruning is scoped by filename prefix, so a one-off tenant export never ages out the nightly whole-database backups, and vice versa.

This is **on-demand only — there is no per-tenant schedule**, because the nightly whole-database backup already contains every tenant; a nightly per-tenant run would only duplicate it. Runs are recorded in `public.ops_run_log` as `tenant_export` and show up on the System Status screen alongside backups and restores.

**Restore a tenant export into a scratch database, never straight over a live schema:**

```bash
openssl enc -d -aes-256-cbc -pbkdf2 -in FILE.dump.enc -pass pass:"$BACKUP_ENCRYPTION_KEY" \
  | pg_restore -d "$SCRATCH_DATABASE_URL" --no-owner
```

## Latest verified restore drill

See [`restore-drill-log.md`](restore-drill-log.md) for the full append-only history. Most recent entry as of this writing:

- Date: 2026-07-20
- Backup: `wholeops_erp_20260720T180402Z.dump.enc` (dev, encrypted)
- Target: `wholeops_erp_test`
- Result: PASS in 3.6s; `public.tenants` (2) and `tenant_default.doctype_meta` (62) read back correctly after decrypt + restore
- Verifier: automated (`manage.ps1 restore-drill`)
