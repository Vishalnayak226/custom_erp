# syntax=docker/dockerfile:1
#
# Backup job for the Railway test copy (items 56.10 / 134.11, ask 422).
#
# The same deploy/backup.sh the droplet runs from cron (pg_dump, encrypt with
# BACKUP_ENCRYPTION_KEY, keep RETAIN_DAYS, write public.backup_runs), here run
# by Railway's cron schedule as its own service, against the Railway Postgres
# service over the private network. deploy/restore_drill.sh is in the image too,
# with the server binary it uses for its integrity checks (-verify-restore).
#
# Build context is the repository root:
#   docker build -f deploy/backup-job/Dockerfile .
# Railway: a service whose dockerfilePath is deploy/backup-job/Dockerfile, a
# volume at /opt/erp/backups, cron "30 20 * * *" (02:00 IST), restart NEVER.
# Variables: DATABASE_URL (the Postgres reference, sslmode=require) and
# BACKUP_ENCRYPTION_KEY. The restore drill is the same image with the start
# command "bash /opt/erp/deploy/restore_drill.sh"; it also needs the app's
# AUDIT_SIGNING_KEY for the audit-evidence check. docs/operations/railway-staging.md
# has the runbook.

FROM golang:1.27.5-bookworm AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/erp-server ./cmd/server

# The client tools must be at least the server's major version (Railway
# Postgres is 16), or pg_dump refuses the server.
FROM postgres:16-bookworm
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl openssl \
 && rm -rf /var/lib/apt/lists/*
WORKDIR /opt/erp
COPY deploy/backup.sh deploy/restore_drill.sh ./deploy/
COPY --from=builder /out/erp-server ./erp-server
ENV BACKUP_DIR=/opt/erp/backups \
    ERP_BIN=/opt/erp/erp-server
# Not the postgres image's server entrypoint: this image only runs the scripts.
ENTRYPOINT []
CMD ["bash", "/opt/erp/deploy/backup.sh"]
