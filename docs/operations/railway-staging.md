---
doc_id: DOC-B0235DD581
title: Railway test copy runbook
type: procedure
status: draft
owner: operations-owner
approvers: [documentation-maintainer, operations-owner]
audience: [maintainers, operations-owner]
applies_to: the Railway test copy only; production stays on the DigitalOcean droplet
authority: canonical
confidentiality: internal
last_verified: 2026-12-02
review_by: 2027-03-02
supersedes: none
superseded_by: none
verification_scope: stood up and checked live on 2026-12-02 (ask 422); the backup job and its restore drill are not yet running
---

# Railway test copy runbook

The Railway project is a **test copy** of the app (item 134.11). Production stays on the
DigitalOcean droplet ([go-live decisions §4](go-live-decisions.md#4-production-hosting-decision-204--2611)).
The copy runs with `ENV=production` so it exercises every production guard, and with the
outside-write kill switch on, so nothing it does reaches a real channel, payment provider,
GSP, mail server or webhook.

## What is there

| Thing | Value |
|---|---|
| URL | `https://customerp-production-4b1e48da.up.railway.app` |
| Project / environment | `adb4add8-65bd-4f32-8119-aec57dd19cb3` / `a8891129-8969-4d32-a27f-57c79329d02c` (production) |
| App service `wholeops_erp` | `b0905e25-26a4-4589-80c4-3e67acc16218`, built from the GitHub repo with the root `Dockerfile` |
| Postgres service | `2e1a764f-9bfe-4228-940d-d5c3b097d263`, PostgreSQL 16, private network only |
| App volume | `wholeops_erp-volume` at `/data` (media in `/data/media`, item 56.4) |
| Database volume | `postgres-volume` at `/var/lib/postgresql/data` |
| Admin | `railadmin` (Super Admin, MFA). The owner keeps the password, TOTP secret and recovery codes in `%USERPROFILE%\.railway\staging-admin.txt`, never in the repository |
| API token | a workspace token in `%USERPROFILE%\.railway\token.txt` |

The seeded `admin`, `cashier1`, `manager1` and `system` accounts are **Inactive**, and the seeded
`admin` password hash was replaced with one nobody knows (`ENV=production` refuses to boot
while the hash `db/migrations/migration.sql` ships is still on that row, `engines/auth.go`).

## Service settings

Railway did not apply `railway.json` on this project: the first deploy skipped the
pre-deploy migration. Every setting is therefore set on the service itself (Railway's
GraphQL `serviceInstanceUpdate`); `railway.json` stays as the record of what the service needs.

| Setting | Value |
|---|---|
| Dockerfile | `Dockerfile` |
| Pre-deploy command | `./erp-server -migrate` |
| Health check | `/api/v1/health`, 120 s |
| Restart | on failure, 5 retries |
| Deploy trigger | none: a push to GitHub does not redeploy. Deploy a commit on purpose (`serviceInstanceDeployV2` with its SHA) and set `GIT_COMMIT` / `BUILD_TIME` to match |

## Variables

Names only; the values are fresh for this copy and live in Railway.

| Variable | Value or rule |
|---|---|
| `DATABASE_URL` | `${{Postgres.DATABASE_URL}}?sslmode=require` (item 56.2) |
| `ENV` | `production` |
| `TRUST_PROXY` / `TRUSTED_PROXY_CIDRS` | `1` / `100.64.0.0/10` (item 56.3, measured 2026-12-02) |
| `TRUSTED_CLIENT_IP_HEADER` | `X-Real-IP` (item 422.1): set it once the release that carries 422.1 is on this copy |
| `CORS_ALLOWED_ORIGINS` | the Railway URL above |
| `ERP_DISABLE_EXTERNAL_SIDE_EFFECTS` | `1`: the kill switch. The boot log says `[ENVIRONMENT] KILLED` and the baseline warns SB-017 |
| `MEDIA_STORE_DIR` | `/data/media` |
| `PORT` | `8080` |
| `JWT_SECRET`, `AUDIT_SIGNING_KEY`, `AUDIT_ARCHIVE_KEY`, `STORED_VALUE_KEY`, `CHANNEL_CREDENTIAL_KEY`, `WEB_PUSH_KEY` | random, made for this copy only |

No live channel, payment, courier or IRP credential is set, and none may be.

## Database link (item 56.2)

The app reaches Postgres over Railway's private network with `sslmode=require`; every app
connection was TLS 1.3 on 2026-12-02. `verify-full` is not possible: Railway's Postgres
certificate is self-signed and Railway publishes no CA for it.

Railway adds a **public TCP proxy** to a new Postgres service. That proxy accepted
`sslmode=disable` from the internet, so it was deleted on 2026-12-02 once the checks that
needed it were done. Add one only for a short task, and delete it after.

## Client address behind Railway's edge (item 56.3)

Measured 2026-12-02 with a throwaway header-echo service:

- The socket peer is Railway's internal proxy, `100.64.0.x`: hence `100.64.0.0/10`.
- Railway's edge **replaces** whatever `X-Forwarded-For` and `X-Real-IP` the caller sends.
  The app receives `X-Forwarded-For: <real client>, <edge node>` and `X-Real-IP: <real client>`.
  A forged header never arrives, so it cannot be used to dodge the login limit.
- The edge node for traffic from India was `sin1`, on CDN77 (Datacamp) hosts in Singapore,
  `152.233.x.x`, with a different address on almost every request.

So `clientIP()` returns **the edge node, not the user**: users who reach the same edge node
share a login rate-limit bucket, and the audit trail records the edge node. Trusting CDN77's
ranges is not a fix, because anyone can rent a CDN77 or Datacamp server. The fix is item 422.1:
with `TRUSTED_CLIENT_IP_HEADER=X-Real-IP` the server reads the client from `X-Real-IP`, and only
when the socket peer is a trusted proxy (`100.64.0.0/10` here), so a caller cannot set it. Without
that variable this copy is fine for testing and **not** for production. After setting it, run the
re-check below: a sign-in must show the caller's own address, not `152.233.x.x`.

**Re-check** at any cutover, or when sign-ins start resolving to `100.64.x.x`: deploy a
header echo (for example `traefik/whoami`) as a temporary service with a public domain, call it
with a forged `X-Forwarded-For` and `X-Real-IP`, read what arrives, then delete the service.

## Backups (item 56.10)

**Railway volume backups: on.** Set on 2026-12-02:

| Volume | Schedule | Kept |
|---|---|---|
| `postgres-volume` | daily and weekly | 6 days, 27 days |
| `wholeops_erp-volume` | daily | 6 days |

A first manual snapshot, `ask422-first`, was taken on 2026-12-02. Restoring a snapshot
replaces the volume's contents; do it from the service's Backups tab.

**Encrypted `pg_dump` job: not running yet.** It is the second, independent copy and the one
that writes `public.backup_runs`. Until it runs, the boot log warns SB-026. The image is
`deploy/backup-job/Dockerfile`: the same `deploy/backup.sh` the droplet runs, on `postgres:16`. To
stand it up, once that file is on GitHub:

1. New service from the same repo, Dockerfile path `deploy/backup-job/Dockerfile`.
2. A volume at `/opt/erp/backups`.
3. Variables: `DATABASE_URL` = `${{Postgres.DATABASE_URL}}?sslmode=require` and a fresh random
   `BACKUP_ENCRYPTION_KEY`. Keep a copy of that key somewhere that is not Railway: without it the
   dumps cannot be read.
4. Cron schedule `30 20 * * *` (02:00 IST), restart policy **never**.
5. Run it once, then check that the boot log of the next app deploy no longer warns SB-026.

**Restore drill.** Same image, start command `bash /opt/erp/deploy/restore_drill.sh`, plus the
app's `AUDIT_SIGNING_KEY` as a reference variable. Run it once, read its log, put the start
command back, and add the result to the [restore drill log](restore-drill-log.md). The full
procedure is in the [backup and restore runbook](backup-restore.md).

## Checking a deploy

1. The deploy's log has no `Refusing to start` line and no blocking `[SECURITY]` finding. On
   2026-12-02 the only warnings were SB-017 (kill switch), SB-019 (no Shopify webhook secret) and SB-026.
2. `GET /api/v1/version` shows the commit you deployed; `GET /api/v1/ready` returns 200.
3. Sign in as `railadmin` with a TOTP code.
