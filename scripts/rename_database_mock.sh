#!/usr/bin/env bash
# Stub harness for deploy/rename_database.sh (480.3): every path (rename, second run, failed connection, refused rename, remote database, both names, revert, env-only). Usage: bash scripts/rename_database_mock.sh <repo root>
set -u
REPO="$1"; SCRIPT="$REPO/deploy/rename_database.sh"
ROOT="$(mktemp -d)"; fails=0
mkbox() {
  local b="$ROOT/$1"; mkdir -p "$b/bin"
  cat > "$b/bin/psql_admin" <<'EOF'
#!/usr/bin/env bash
sql=""; while [ $# -gt 0 ]; do [ "$1" = -c ] && { sql="$2"; shift; }; shift; done
case "$sql" in
  *"FROM pg_database WHERE datname = '"*) n="${sql#*datname = \'}"; n="${n%\'*}"; grep -qx "$n" "$BOX/dbs" && echo 1 || echo 0 ;;
  *pg_terminate_backend*|*pg_stat_activity*) echo 0 ;;
  "ALTER DATABASE "*) [ -n "${FAIL_ALTER:-}" ] && exit 1; set -- $sql; sed -i "s/^$3\$/$6/" "$BOX/dbs"; echo "ALTER $3 $6" >> "$BOX/log" ;;
  "SHOW hba_file") echo "$BOX/pg_hba.conf" ;;
  *pg_reload_conf*) echo t; echo reload >> "$BOX/log" ;;
  *) echo "unexpected sql: $sql" >&2; exit 9 ;;
esac
EOF
  cat > "$b/bin/psql_app" <<'EOF'
#!/usr/bin/env bash
[ -n "${FAIL_CONNECT:-}" ] && exit 2
db="${1##*/}"; db="${db%%\?*}"; db="${db%\"}"
grep -qx "$db" "$BOX/dbs" && echo "$db" || exit 2
EOF
  printf '#!/usr/bin/env bash\n"$@"\n' > "$b/bin/sudo"
  printf '#!/usr/bin/env bash\necho "systemctl $*" >> "$BOX/log"\n' > "$b/bin/systemctl"
  printf '#!/usr/bin/env bash\nexit 0\n' > "$b/bin/sleep"
  chmod +x "$b/bin/"*
  printf '%s\n' "${2}" > "$b/dbs"
  cat > "$b/erp.env" <<EOF
# DATABASE_URL=postgres://x@localhost/custom_erp kept as a comment
DATABASE_URL=postgres://erp:pass@${3:-localhost}:5432/custom_erp?sslmode=disable
REPORT_DATABASE_URL="postgres://erp:pass@localhost:5432/custom_erp"
AUDIT_ARCHIVE_KEY_FILE=/opt/erp/.config/custom_erp/audit_archive_key.local
EOF
  printf '%s\n' '# TYPE DATABASE USER ADDRESS METHOD' 'local all postgres peer' 'host custom_erp erp 127.0.0.1/32 scram-sha-256' '# host custom_erp other 10.0.0.0/8 md5' > "$b/pg_hba.conf"
  cp "$b/erp.env" "$b/erp.env.orig"; cp "$b/pg_hba.conf" "$b/pg_hba.conf.orig"
  echo "$b"
}
run() { # box [args...] -> sets out, rc
  local b="$1"; shift
  out="$(BOX="$b" PATH="$b/bin:$PATH" ERP_ENV_FILE="$b/erp.env" REMOTE_DIR="$b" PSQL_ADMIN="$b/bin/psql_admin" PSQL_APP="$b/bin/psql_app" bash "$SCRIPT" "$@" 2>&1)"; rc=$?
}
check() { if eval "$2"; then echo "ok   $1"; else echo "FAIL $1 :: $out"; fails=$((fails+1)); fi; }

b="$(mkbox done custom_erp)"; run "$b"
check "rename: done, rc 0" '[ $rc = 0 ] && [[ "$out" == RENAME-DONE* ]]'
check "rename: database renamed" '[ "$(cat $b/dbs)" = wholeops_erp ]'
check "rename: both URL lines point at the new name" 'grep -q "^DATABASE_URL=postgres://erp:pass@localhost:5432/wholeops_erp?sslmode=disable$" $b/erp.env && grep -q "^REPORT_DATABASE_URL=\"postgres://erp:pass@localhost:5432/wholeops_erp\"$" $b/erp.env'
check "rename: comment and key path untouched" 'grep -q "^# DATABASE_URL=postgres://x@localhost/custom_erp kept" $b/erp.env && grep -q "/.config/custom_erp/audit_archive_key.local" $b/erp.env'
check "rename: pg_hba accepts both names, comment untouched, reloaded" 'grep -q "^host custom_erp,wholeops_erp erp 127.0.0.1/32" $b/pg_hba.conf && grep -q "^# host custom_erp other" $b/pg_hba.conf && grep -q reload $b/log'
check "rename: stopped then started erp" '[ "$(grep systemctl $b/log | tr "\n" " ")" = "systemctl stop erp systemctl start erp " ]'
check "rename: old erp.env kept" 'cmp -s $b/erp.env.orig $b/erp.env.pre-wholeops'
run "$b"
check "second run: skipped, rc 0" '[ $rc = 0 ] && [[ "$out" == RENAME-SKIPPED* ]] && [ "$(grep -c ALTER $b/log)" = 1 ]'
run "$b" revert
check "revert after done: rc 2, old name, erp.env and pg_hba back" '[ $rc = 2 ] && [ "$(cat $b/dbs)" = custom_erp ] && cmp -s $b/erp.env $b/erp.env.orig && cmp -s $b/pg_hba.conf $b/pg_hba.conf.orig'

b="$(mkbox connect custom_erp)"; FAIL_CONNECT=1 run "$b"
check "connection fails: reverted rc 2, all put back, erp started" '[ $rc = 2 ] && [[ "$out" == RENAME-REVERTED* ]] && [ "$(cat $b/dbs)" = custom_erp ] && cmp -s $b/erp.env $b/erp.env.orig && cmp -s $b/pg_hba.conf $b/pg_hba.conf.orig && [ "$(grep systemctl $b/log | tail -1)" = "systemctl start erp" ]'

b="$(mkbox alter custom_erp)"; FAIL_ALTER=1 run "$b"
check "rename refused by postgres: rc 2, nothing changed, erp started" '[ $rc = 2 ] && [ "$(cat $b/dbs)" = custom_erp ] && cmp -s $b/erp.env $b/erp.env.orig && [ ! -f $b/erp.env.pre-wholeops ] && [ "$(grep systemctl $b/log | tail -1)" = "systemctl start erp" ]'

b="$(mkbox remote custom_erp db.example.com)"; run "$b"
check "database on another host: skipped, nothing touched" '[ $rc = 0 ] && [[ "$out" == RENAME-SKIPPED*"not on this box"* ]] && cmp -s $b/erp.env $b/erp.env.orig && [ ! -f $b/log ]'

b="$(mkbox both "$(printf 'custom_erp\nwholeops_erp')")"; run "$b"
check "both names exist: skipped, nothing touched" '[ $rc = 0 ] && [[ "$out" == RENAME-SKIPPED*"both"* ]] && cmp -s $b/erp.env $b/erp.env.orig'

b="$(mkbox envonly wholeops_erp)"; run "$b"
check "renamed earlier, erp.env not: env fixed, no ALTER" '[ $rc = 0 ] && [[ "$out" == RENAME-DONE* ]] && ! grep -q ALTER $b/log && grep -q "/wholeops_erp?sslmode" $b/erp.env'

rm -rf "$ROOT"
echo "failures: $fails"; [ "$fails" = 0 ]
