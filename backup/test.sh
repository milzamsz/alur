#!/usr/bin/env bash
# Proves the backup scripts against a real PostgreSQL 19 and real restic, with two local directories
# standing in for R2 and Drive (BACKUP_ALLOW_LOCAL=1). It cannot prove the cloud side: credentials,
# network, and Drive quotas are checked by the monthly restore drill on the real destinations.
#
#   ALUR_V2_TEST_POSTGRES_URL=postgres://... RESTIC=/path/to/restic PG_BIN=/path/to/pg19/bin backup/test.sh
set -euo pipefail
cd "$(dirname "$0")/.."
: "${ALUR_V2_TEST_POSTGRES_URL:?Set ALUR_V2_TEST_POSTGRES_URL, a superuser URL on a disposable server}"
export GOTOOLCHAIN=${GOTOOLCHAIN:-go1.27.5}
if [[ -n "${RESTIC:-}" ]]; then export PATH="$(dirname "$RESTIC"):$PATH"; fi
# pg_dump must be the server's major version or newer. PG_BIN points at the PostgreSQL 19 client tools.
if [[ -n "${PG_BIN:-}" ]]; then export PATH="$PG_BIN:$PATH"; fi
for t in restic psql pg_dump pg_restore go; do command -v "$t" >/dev/null || { echo "missing tool: $t" >&2; exit 2; }; done

tmp=$(mktemp -d); sfx=$$
src=alur_bk_src_$sfx; dst=alur_bk_dst_$sfx; dst2=alur_bk_dst2_$sfx
admin=$ALUR_V2_TEST_POSTGRES_URL
dburl() { echo "${admin%/*}/$1"; }
cleanup() {
  psql -X -q "$admin" -c "DROP DATABASE IF EXISTS $src WITH (FORCE)" -c "DROP DATABASE IF EXISTS $dst WITH (FORCE)" -c "DROP DATABASE IF EXISTS $dst2 WITH (FORCE)" >/dev/null 2>&1 || true
  rm -rf -- "$tmp"
}
trap cleanup EXIT

fails=0
ok()   { echo "ok - $1" >&2; }
bad()  { echo "NOT OK - $1" >&2; fails=$((fails + 1)); }
check() { local name=$1; shift; if "$@"; then ok "$name"; else bad "$name"; fi; }
fails_with() { ! "$@" >/dev/null 2>&1; }

# a migrated database with some data
psql -X -q "$admin" -c "CREATE DATABASE $src"
DATABASE_URL=$(dburl $src) APP_ENV=development go run ./cmd/alur migrate >/dev/null 2>&1
psql -X -q "$(dburl $src)" -c "INSERT INTO users (id, email, name) VALUES (gen_random_uuid(), 'ada@example.com', 'Ada'), (gen_random_uuid(), 'bob@example.com', 'Bob')"

printf 'r2-secret-1' > "$tmp/r2.pw"; printf 'drive-secret-2' > "$tmp/drive.pw"
export R2_REPOSITORY=$tmp/r2 DRIVE_REPOSITORY=$tmp/drive R2_PASSWORD_FILE=$tmp/r2.pw DRIVE_PASSWORD_FILE=$tmp/drive.pw
export BACKUP_ALLOW_LOCAL=1 BACKUP_CLIENT=test BACKUP_WORKDIR=$tmp BACKUP_STATUS_FILE=$tmp/status
export PGDATABASE=$src PGHOST=${PGHOST:-localhost}
mkdir "$tmp/stage"; export BACKUP_WORKDIR=$tmp/stage
restic -r "$R2_REPOSITORY" --password-file "$R2_PASSWORD_FILE" init >/dev/null
restic -r "$DRIVE_REPOSITORY" --password-file "$DRIVE_PASSWORD_FILE" init >/dev/null
snaps() { restic -r "$1" --password-file "$2" snapshots --json | python3 -c 'import sys,json;print(len(json.load(sys.stdin)))'; }
statusv() { [[ -f "$BACKUP_STATUS_FILE" ]] && sed -n "s/^$1=//p" "$BACKUP_STATUS_FILE" || true; }

# --- 1. both destinations get a snapshot and the status file says so
check "backup succeeds" backup/backup.sh >/dev/null
check "r2 has one snapshot" test "$(snaps "$R2_REPOSITORY" "$R2_PASSWORD_FILE")" = 1
check "drive has one snapshot" test "$(snaps "$DRIVE_REPOSITORY" "$DRIVE_PASSWORD_FILE")" = 1
check "status records both successes" test -n "$(statusv r2_last_success)" -a -n "$(statusv drive_last_success)"
check "no staging files are left behind" test -z "$(ls -A "$BACKUP_WORKDIR")"
drive_ok=$(statusv drive_last_success)

# --- 2. one broken destination does not stop the other, and is reported
sleep 1
mv "$DRIVE_REPOSITORY" "$tmp/drive.moved"
if backup/backup.sh >/dev/null 2>&1; then bad "a broken destination must make the run fail"; else ok "a broken destination fails the run"; fi
check "the working destination still got its snapshot" test "$(snaps "$R2_REPOSITORY" "$R2_PASSWORD_FILE")" = 2
check "the failed destination keeps its old success time" test "$(statusv drive_last_success)" = "$drive_ok"
check "the failed destination still records the attempt" test "$(statusv drive_last_attempt)" -gt "$drive_ok"
check "the working destination moved its success time" test "$(statusv r2_last_success)" -gt "$drive_ok"
mv "$tmp/drive.moved" "$DRIVE_REPOSITORY"

# --- 3. the scripts refuse unsafe setups
check "refuses one password for both repositories" fails_with env DRIVE_PASSWORD_FILE="$R2_PASSWORD_FILE" backup/backup.sh
cp "$R2_PASSWORD_FILE" "$tmp/r2-copy.pw"
check "refuses two files with the same password" fails_with env DRIVE_PASSWORD_FILE="$tmp/r2-copy.pw" backup/backup.sh
check "refuses a local directory as a repository without the test switch" fails_with env BACKUP_ALLOW_LOCAL= backup/backup.sh
check "refuses a bad client name" fails_with env BACKUP_CLIENT='a b;rm' backup/backup.sh

# --- 4. restore: files, checksums, and an empty database
check "restores the latest r2 snapshot" backup/restore.sh r2 latest "$tmp/out-r2" >/dev/null
check "restores the latest drive snapshot" backup/restore.sh drive latest "$tmp/out-drive" >/dev/null
check "refuses an existing directory" fails_with backup/restore.sh r2 latest "$tmp/out-r2"
check "refuses a bad snapshot id" fails_with backup/restore.sh r2 'x;y' "$tmp/out-bad"
psql -X -q "$admin" -c "CREATE DATABASE $dst"
check "loads into an empty database" backup/restore.sh r2 latest "$tmp/out-r2-db" --into-database "$dst" >/dev/null
check "the restored data matches the source" test "$(psql -X -At "$(dburl $dst)" -c 'SELECT count(*) FROM users')" = 2
check "the restored schema version matches" test "$(psql -X -At "$(dburl $dst)" -c 'SELECT max(version_id) FROM goose_db_version')" = "$(psql -X -At "$(dburl $src)" -c 'SELECT max(version_id) FROM goose_db_version')"
check "refuses a database that already has tables" fails_with backup/restore.sh r2 latest "$tmp/out-r2-db2" --into-database "$dst"

# --- 5. damage is detected
backup/restore.sh drive latest "$tmp/out-tamper" >/dev/null
echo "tampered" >> "$tmp/out-tamper/database.dump"
check "a changed dump fails its checksum" fails_with bash -c "cd '$tmp/out-tamper' && sha256sum --check --quiet SHA256SUMS"
# A snapshot whose dump no longer matches its checksums (something altered the files before they were
# stored) must be refused by restore.sh itself, not merely noticed by hand.
(cd "$tmp/out-tamper" && restic -r "$DRIVE_REPOSITORY" --password-file "$DRIVE_PASSWORD_FILE" backup --quiet --tag tampered -- . >/dev/null)
check "restore refuses a snapshot whose files do not match their checksums" fails_with backup/restore.sh drive latest "$tmp/out-refused"
check "restic check passes on both repositories" bash -c "restic -r '$R2_REPOSITORY' --password-file '$R2_PASSWORD_FILE' check >/dev/null && restic -r '$DRIVE_REPOSITORY' --password-file '$DRIVE_PASSWORD_FILE' check >/dev/null"
check "a wrong password cannot open a repository" fails_with restic -r "$R2_REPOSITORY" --password-file "$DRIVE_PASSWORD_FILE" snapshots

# --- 6. retention only shows what it would do unless told, and touches one destination
# Keeping one daily snapshot makes the older of two same-day snapshots removable.
export KEEP_DAILY=1 KEEP_WEEKLY=0 KEEP_MONTHLY=0
check "r2 has two snapshots to choose from" test "$(snaps "$R2_REPOSITORY" "$R2_PASSWORD_FILE")" = 2
check "forget names what it would remove" bash -c "backup/forget.sh r2 | grep -qi 'remove'"
check "forget removes nothing by default" test "$(snaps "$R2_REPOSITORY" "$R2_PASSWORD_FILE")" = 2
check "forget wants a destination" fails_with backup/forget.sh
check "forget refuses an unknown option" fails_with backup/forget.sh r2 --everything
check "forget --apply applies the policy" bash -c "backup/forget.sh r2 --apply >/dev/null"
check "r2 kept the newest snapshot only" test "$(snaps "$R2_REPOSITORY" "$R2_PASSWORD_FILE")" = 1
check "the other destination was untouched by it" test "$(snaps "$DRIVE_REPOSITORY" "$DRIVE_PASSWORD_FILE")" = 2

echo
if (( fails > 0 )); then echo "$fails check(s) failed" >&2; exit 1; fi
echo "backup scripts: all checks passed"
