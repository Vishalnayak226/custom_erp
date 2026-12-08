#!/usr/bin/env bash
# Swap in the new binary + public/, migrate, restart, health-check, and
# automatically roll back to the pre-deploy build if the new one does not
# come up healthy -- so a bad deploy degrades to "briefly retried, then back
# to the last-known-good build" instead of an unattended crash loop.
#
# Written after the 2026-09-13 incident (docs/ai_handover.md SS6,
# docs/micro_checklist.md's "Production deploy blocker" section): a deploy
# hit engines/security_baseline.go's production fail-fast gate, the new
# binary refused to boot, systemd's Restart=on-failure crash-looped the box
# for ~90s, and the rollback that ended it was done by hand over SSH because
# nothing here could do it automatically. This script is that missing net.
#
# Kept as its own file rather than a PowerShell here-string in deploy.ps1 on
# purpose: deploy.ps1's existing heredoc comments already document two
# separate bugs from bash logic living inside a PowerShell double-quoted
# string (CRLF line endings, and `$var` being eaten by PowerShell
# interpolation before bash ever sees it). A real, LF-normalized file
# (.gitattributes already forces LF for deploy/*.sh, same as migrate.sh and
# backup.sh) sidesteps both classes of bug entirely.
#
# Invoked by deploy.ps1 over ssh, after it has already scp'd
# erp-server.new (+ its signature erp-server.new.sig and the release public
# key deploy/release-signing.pub, Stage 49.10.6b.3) / public/ / db/ / this
# file into REMOTE_DIR:
#   REMOTE_DIR=/opt/erp DEPLOY_COMMIT=abc1234 bash remote_deploy.sh
#
# Exits 0 only on DEPLOY-OK. Exits 1 on DEPLOY-REFUSED (49.10.6b.3: the new
# binary's signature did not check out; nothing was run or swapped), on DEPLOY-ROLLED-BACK (new build was
# unhealthy but the previous one is confirmed serving again) or
# DEPLOY-ROLLBACK-FAILED (worse: needs a human on the box right now) --
# deploy.ps1 treats both as a failed deploy, distinguished only for whoever
# is reading the output.
set -euo pipefail

REMOTE_DIR="${REMOTE_DIR:?set REMOTE_DIR, e.g. /opt/erp}"
DEPLOY_COMMIT="${DEPLOY_COMMIT:-unknown}"
# Stage 90.5: deploy.ps1 sends the ledger note base64-encoded, so its commas,
# colons, dashes and line breaks reach the ledger intact through ssh and bash.
if [ -n "${DEPLOY_NOTES_B64:-}" ]; then
  DEPLOY_NOTES="$(printf '%s' "$DEPLOY_NOTES_B64" | base64 -d)"
fi
# Stage 50/BLD-006 shipped the two halves of the expected-commit health check
# out of step, and the 2026-10-05 deploy of 4847ce6 is what surfaced it: this
# pointed at "/", which http.Dir serves index.html from, so the body
# wait_healthy searched for "git_commit":"<commit>" was HTML and the match
# could never succeed. Every deploy therefore burned all 15 attempts and
# auto-rolled back a binary that had in fact started cleanly, while the
# rollback's own check passed because it is called with no expected commit
# and a 200 from "/" was enough. handleHealth - the endpoint whose own
# comment says wait_healthy polls it - is the one that actually echoes
# git_commit, and it pings the DB rather than just proving a static file
# can be served, so it is the correct target for both calls.
HEALTH_URL="http://127.0.0.1:8080/api/v1/health"
UI_URL="http://127.0.0.1:8080/"
HEALTH_RETRIES=15
HEALTH_INTERVAL=1

cd "$REMOTE_DIR"

# Same Slack-compatible webhook convention as backup.sh's alert_ops -- one
# OPS_ALERT_WEBHOOK_URL (already sourced from /etc/erp/erp.env by the caller)
# covers app alerts, backup alerts and now deploy alerts. Unset = silent
# no-op, so dev/staging boxes need no configuration.
alert_ops() {
  [ -n "${OPS_ALERT_WEBHOOK_URL:-}" ] || return 0
  host="$(hostname -s 2>/dev/null || echo unknown-host)"
  text=":rotating_light: [DEPLOY] $host: $1"
  escaped="$(printf '%s' "$text" | sed -e 's/\\/\\\\/g' -e 's/"/\\"/g' | tr -d '\000-\037')"
  curl -fsS -m 10 -X POST -H 'Content-Type: application/json' \
    --data "{\"text\":\"$escaped\"}" "$OPS_ALERT_WEBHOOK_URL" >/dev/null 2>&1 \
    || echo "[WARN] deploy alert webhook delivery failed" >&2
  return 0
}

# Real signal, not a single sleep-then-check guess: a crash-looping unit can
# read back "activating" or even a stale "active" a moment after systemd's
# Restart=on-failure fires it again, so poll both the unit state and an
# actual HTTP response for a few seconds before deciding either way. Every
# branch below uses `if`, never a bare `cmd && cmd` statement, because a
# false left-hand side in a bare AND-list still trips `set -e` -- the one
# other footgun this file exists to avoid, alongside the CRLF/interpolation
# ones described above.
#
# Stage 50/BLD-006: takes an optional expected-commit argument. A 200 alone
# used to be treated as "the new deploy is healthy" - but if `systemctl
# restart` itself silently failed (see the guarded calls below), the OLD
# process can still be the one answering 200, and this would have reported
# DEPLOY-OK for a deploy that never actually took effect (found via
# docs/qa/audit_deploy_mock.py's restart-fails case - a real false success,
# not a hypothetical). /api/v1/health now echoes git_commit; when an expected
# commit is given, a live 200 from a DIFFERENT commit keeps polling/fails
# exactly like an unhealthy response would, instead of being counted as
# success. Called with no argument for the rollback's own check below, since
# this script does not currently track the prior build's commit hash to
# compare against - that narrower gap is not this fix's scope.
wait_healthy() {
  local expected_commit="${1:-}"
  local attempt=0
  while [ "$attempt" -lt "$HEALTH_RETRIES" ]; do
    sleep "$HEALTH_INTERVAL"
    attempt=$((attempt + 1))
    if ! systemctl is-active --quiet erp; then
      continue
    fi
    body="$(curl -s -m 3 "$HEALTH_URL" || true)"
    code="$(curl -s -o /dev/null -w '%{http_code}' -m 3 "$HEALTH_URL" || true)"
    if [ "$code" != "200" ]; then
      continue
    fi
    # The API being up is not the app being up: the 2026-10-07 outage had
    # health at 200 while every page was 403 (unreadable public/). Require
    # the frontend to be served too, for the deploy and the rollback alike.
    ui_code="$(curl -s -o /dev/null -w '%{http_code}' -m 3 "$UI_URL" || true)"
    if [ "$ui_code" != "200" ]; then
      continue
    fi
    if [ -z "$expected_commit" ]; then
      return 0
    fi
    case "$body" in
      *"\"git_commit\":\"$expected_commit\""*) return 0 ;;
    esac
  done
  return 1
}

# --- Stage 49.10.6b.3: the new binary runs only if the release machine
# signed it. deploy.ps1 signs erp-server.new with the release key (a file on
# the release machine, never in the repo) and ships erp-server.new.sig and
# the matching public key beside it. Checked here, before anything below runs
# the new binary (migrate.sh is the first that would) and before anything is
# swapped, with this box's own openssl against the key this box already
# trusts (RELEASE_SIGNING_PIN). The first signed deploy pins the key it
# brings - there is nothing to compare it with yet; from then on a missing
# signature, a changed binary or another key stops the deploy here
# (DEPLOY-REFUSED) with the live build untouched. The refused binary is kept,
# not executable, as erp-server.failed-unsigned-<time> for whoever looks into
# it (server_cleanup.sh drops it after 7 days, like any failed build).
RELEASE_SIGNING_PIN="${RELEASE_SIGNING_PIN:-/etc/erp/release-signing.pub}"
refuse_deploy() {
  echo "[REFUSED] $1" >&2
  if [ -f erp-server.new ]; then
    held="erp-server.failed-unsigned-$(date -u +%Y%m%dT%H%M%SZ)"
    if mv erp-server.new "$held"; then chmod 600 "$held" || true; fi
  fi
  rm -rf public.new
  alert_ops "deploy of $DEPLOY_COMMIT REFUSED before the swap: $1 - production stays on the live build."
  echo DEPLOY-REFUSED
  exit 1
}
# The key's short name: the first 16 hex digits of the SHA-256 of its DER,
# as cmd/releasesign fingerprint prints it on the release machine.
key_fingerprint() {
  openssl pkey -pubin -in "$1" -outform DER 2>/dev/null | sha256sum | cut -c1-16
}
verify_release_signature() {
  local shipped="deploy/release-signing.pub" sig="erp-server.new.sig" help
  [ -f erp-server.new ] || refuse_deploy "there is no erp-server.new to deploy"
  [ -s "$sig" ] || refuse_deploy "erp-server.new came without its signature ($sig) - deploy with deploy/deploy.ps1, which signs it"
  [ -s "$shipped" ] || refuse_deploy "the release public key did not come with the build ($shipped)"
  help="$(openssl pkeyutl -help 2>&1 || true)"
  case "$help" in
    *-rawin*) ;;
    *) refuse_deploy "this server's openssl ($(openssl version 2>/dev/null || echo 'not installed')) cannot check an ed25519 signature - OpenSSL 3 is needed" ;;
  esac
  if [ ! -s "$RELEASE_SIGNING_PIN" ]; then
    openssl pkey -pubin -in "$shipped" -noout >/dev/null 2>&1 \
      || refuse_deploy "the shipped release key ($shipped) is not a public key"
    install -m 644 "$shipped" "$RELEASE_SIGNING_PIN" 2>/dev/null \
      || sudo -n install -m 644 "$shipped" "$RELEASE_SIGNING_PIN" 2>/dev/null \
      || refuse_deploy "could not pin the release key at $RELEASE_SIGNING_PIN"
    echo "RELEASE-KEY-PINNED $(key_fingerprint "$RELEASE_SIGNING_PIN") at $RELEASE_SIGNING_PIN (first signed deploy)"
  elif [ "$(tr -d ' \r\n' < "$RELEASE_SIGNING_PIN")" != "$(tr -d ' \r\n' < "$shipped")" ]; then
    refuse_deploy "the release key changed: this server trusts $(key_fingerprint "$RELEASE_SIGNING_PIN"), the build is signed by $(key_fingerprint "$shipped"). If the key was replaced on purpose, put the new release/signing.pub at $RELEASE_SIGNING_PIN by hand first"
  fi
  if ! openssl pkeyutl -verify -pubin -inkey "$RELEASE_SIGNING_PIN" -rawin -in erp-server.new -sigfile "$sig" >/dev/null 2>&1; then
    refuse_deploy "the signature on erp-server.new does not verify against the release key $(key_fingerprint "$RELEASE_SIGNING_PIN") - it is not the binary the release machine signed"
  fi
  echo "RELEASE-SIGNATURE-OK $(key_fingerprint "$RELEASE_SIGNING_PIN")"
}
verify_release_signature

# --- 480.3: the database's one-time rename, custom_erp -> wholeops_erp, done
# by rename_database.sh while the live build keeps serving (a few seconds
# stopped). It does nothing once erp.env names wholeops_erp. If the live build
# is not healthy on the renamed database, the rename is undone and the deploy
# refused, so nothing is swapped on top of a changed database name.
if [ -f "$REMOTE_DIR/deploy/rename_database.sh" ]; then
  rename_rc=0
  rename_out="$(bash "$REMOTE_DIR/deploy/rename_database.sh" 2>&1)" || rename_rc=$?
  printf '%s\n' "$rename_out"
  if [ "$rename_rc" -eq 1 ]; then
    alert_ops "deploy of $DEPLOY_COMMIT: the database rename failed and could not be put back - needs a human now. $rename_out"
    echo DEPLOY-ROLLBACK-FAILED
    exit 1
  elif [ "$rename_rc" -ne 0 ]; then
    alert_ops "deploy of $DEPLOY_COMMIT REFUSED before the swap: the database rename was undone. $rename_out"
    echo DEPLOY-REFUSED
    exit 1
  fi
  if printf '%s\n' "$rename_out" | grep -q '^RENAME-DONE'; then
    set -a; . "${ERP_ENV_FILE:-/etc/erp/erp.env}"; set +a
    if ! wait_healthy; then
      rename_rc=0
      bash "$REMOTE_DIR/deploy/rename_database.sh" revert || rename_rc=$?
      alert_ops "deploy of $DEPLOY_COMMIT REFUSED before the swap: the live build was not healthy on the renamed database, so the rename was undone (rc $rename_rc)."
      if [ "$rename_rc" -eq 1 ]; then echo DEPLOY-ROLLBACK-FAILED; else echo DEPLOY-REFUSED; fi
      exit 1
    fi
  fi
fi

# --- Snapshot the pre-deploy release before touching anything. db/ is
# deliberately not snapshotted: migrations are additive and applied below
# with the new binary regardless of whether the swap that follows succeeds,
# matching the accepted "schema stays forward, only the binary/static files
# roll back" posture from the 2026-09-13 incident.
rm -rf erp-server.prev public.prev
if [ -f erp-server ]; then
  cp -a erp-server erp-server.prev
fi
if [ -d public ]; then
  cp -a public public.prev
fi

# 2026-10-07 outage: public.new arrives via `scp -r` as the ssh user (root)
# with the Windows-side directory mode (drwx------), and nothing reset it, so
# after activation the service user could not read the frontend - every page
# returned 403 while /api/v1/health stayed 200 and the deploy reported OK.
# Give the staged frontend to whoever owns REMOTE_DIR (the service user) with
# world-readable modes BEFORE anything is swapped, so a failure here aborts the
# deploy with the old release untouched.
if [ -d public.new ]; then
  owner="$(stat -c '%U:%G' "$REMOTE_DIR")"
  chown -R "$owner" public.new
  find public.new -type d -exec chmod 755 {} +
  find public.new -type f -exec chmod 644 {} +
fi

chmod +x erp-server.new
ERP_BINARY="$REMOTE_DIR/erp-server.new" bash "$REMOTE_DIR/deploy/migrate.sh"
mv erp-server.new erp-server
chmod +x erp-server
# Stage 50/BLD-005: activate the staged frontend here, in the same place and
# the same way the binary swap above already does - deploy.ps1 now ships the
# new public/ to public.new rather than overwriting the live directory, so
# the snapshot above is a genuine pre-deploy copy and this activation (or its
# rollback further down) is what the binary/frontend pairing actually
# depends on staying in lockstep.
if [ -d public.new ]; then
  rm -rf public
  mv public.new public
fi
# Stage 50/BLD-006: this was a bare `sudo systemctl restart erp` under
# `set -e` - if systemctl itself failed (permission slip, unit file error,
# the service manager briefly unavailable), the WHOLE script died right
# here, before wait_healthy or any of the rollback logic below ever ran. The
# new binary/public were already activated, so that left the box in a
# half-deployed state with no rollback attempted and no DEPLOY-* marker
# printed at all - deploy.ps1 would report "remote deploy script did not
# reach any recognized end state", not a clean failure. `|| true` lets
# wait_healthy make the real call below: a restart that failed outright is
# just another way the service isn't healthy, and the existing rollback path
# already handles that correctly regardless of which symptom caused it.
sudo systemctl restart erp || true

if wait_healthy "$DEPLOY_COMMIT"; then
  # Stage 90: the healthy build records itself in the release ledger and stamps
  # every client with its version. A failure here is reported, not fatal - the
  # deploy itself already succeeded.
  if ! "$REMOTE_DIR/erp-server" -record-release -by "${DEPLOY_BY:-deploy}" -notes "${DEPLOY_NOTES:-}"; then
    echo "[WARN] $DEPLOY_COMMIT is live but was not recorded in the release ledger" >&2
  fi
  # Stage 90.3: 840909b ran as 0.1.0 before the ledger existed. A backfill
  # stamps no client, and the same commit + version is never added twice, so
  # every deploy after the first is a no-op here.
  "$REMOTE_DIR/erp-server" -record-release -version 0.1.0 -commit 840909b -at 2026-10-18T04:45:51Z \
    -by backfill -notes "Stage 90.3: deployed before the release ledger" >/dev/null \
    || echo "[WARN] the 0.1.0 (840909b) backfill row was not recorded" >&2
  # Stage 109.3: keep the daily cleanup schedule current and run one pass now
  # (it prunes the rollback copies beyond the newest three). Not fatal - the
  # deploy itself already succeeded.
  if [ -f "$REMOTE_DIR/deploy/install_cleanup_cron.sh" ]; then
    sudo -n bash "$REMOTE_DIR/deploy/install_cleanup_cron.sh" >/dev/null 2>&1 \
      || echo "[WARN] the daily cleanup schedule was not installed (needs root)" >&2
    sudo -n bash "$REMOTE_DIR/deploy/server_cleanup.sh" 2>&1 | tail -n 1 || true
  fi
  # Item 290.2: where point-in-time recovery is on, Postgres calls a copy of
  # pitr.sh outside this folder; bring it, the key and the cron lines up to
  # date. Never restarts anything, never turns it on. Not fatal.
  if [ -f "$REMOTE_DIR/deploy/install_pitr.sh" ]; then
    sudo -n bash "$REMOTE_DIR/deploy/install_pitr.sh" --refresh 2>&1 | grep -E 'PITR-|ERROR' \
      || echo "[WARN] point-in-time recovery was not refreshed (needs root)" >&2
  fi
  # Stage 109.11: the live systemd unit follows the repo's deploy/erp.service.
  # The installer does nothing when they match, and puts the old unit back by
  # itself if the ERP is not healthy on the new one - the deploy stands either way.
  if [ -f "$REMOTE_DIR/deploy/install_service_unit.sh" ]; then
    unit_out="$(sudo -n bash "$REMOTE_DIR/deploy/install_service_unit.sh" 2>&1)" || true   # a rollback must not end this script before DEPLOY-OK
    echo "$unit_out" | grep -E 'SERVICE-|exposure|WARN' || true
    echo "$unit_out" | grep -q 'SERVICE-ROLLED-BACK\|SERVICE-ROLLBACK-FAILED' && alert_ops "the new erp.service unit did not come up healthy after deploying $DEPLOY_COMMIT; the old unit is back - check deploy/erp.service"
  fi
  echo DEPLOY-OK
  exit 0
fi

echo "[ROLLBACK] $DEPLOY_COMMIT did not become healthy within $((HEALTH_RETRIES * HEALTH_INTERVAL))s -- reverting to the pre-deploy build" >&2
journalctl -u erp -n 60 --no-pager 2>&1 | tail -n 60 || true

mv erp-server "erp-server.failed-$(date -u +%Y%m%dT%H%M%SZ)"
if [ ! -f erp-server.prev ]; then
  echo "[ROLLBACK] no erp-server.prev on this box -- this looks like the first deploy here, cannot auto-rollback" >&2
  alert_ops "deploy of $DEPLOY_COMMIT failed its health check and there is NO previous build to roll back to -- needs immediate manual attention."
  echo DEPLOY-ROLLBACK-FAILED
  exit 1
fi
mv erp-server.prev erp-server
chmod +x erp-server
if [ -d public.prev ]; then
  rm -rf public
  mv public.prev public
fi
# Stage 50/BLD-006: same bare-restart-under-set-e problem as the activation
# restart above, but here it is worse - this IS already the rollback path,
# so dying here on a restart failure skipped the DEPLOY-ROLLBACK-FAILED
# branch and its alert entirely, exiting via `set -e`'s own untrapped error
# instead. This is "the rollback's own restart failure" case: `|| true` lets
# the wait_healthy check below fail honestly and fall through to the
# DEPLOY-ROLLBACK-FAILED branch that already exists for exactly this.
sudo systemctl restart erp || true

if wait_healthy; then
  alert_ops "deploy of $DEPLOY_COMMIT failed its health check and was automatically rolled back -- service restored."
  echo DEPLOY-ROLLED-BACK
  exit 1
fi

alert_ops "deploy of $DEPLOY_COMMIT failed its health check AND the rollback did not come back healthy either -- needs immediate manual attention."
echo DEPLOY-ROLLBACK-FAILED
exit 1
