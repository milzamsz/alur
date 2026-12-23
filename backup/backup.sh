#!/usr/bin/env bash
# Logical backup of the Alur database into two independent restic repositories (R2 and Google Drive).
#
#   PGSERVICE (or PGHOST/PGDATABASE/...) names the database; the password comes from PGPASSFILE, never from
#   a command line. Use a read-only role.
#   R2_REPOSITORY / R2_PASSWORD_FILE and DRIVE_REPOSITORY / DRIVE_PASSWORD_FILE are separate repositories
#   with separate keys. BACKUP_WORKDIR is encrypted staging space. BACKUP_STATUS_FILE records the last
#   attempt and last success per destination, which the app exports as backup age.
#
# Both destinations are always tried. The exit status is 1 if either failed, so a scheduler alerts on
# one broken copy while the other still gets its snapshot. Nothing is pruned here (see forget.sh).
set -euo pipefail
umask 077
here=$(cd "$(dirname "$0")" && pwd)
# shellcheck source=lib.sh
. "$here/lib.sh"

: "${BACKUP_CLIENT:?Set BACKUP_CLIENT, a short name for this installation}"
: "${BACKUP_WORKDIR:?Set BACKUP_WORKDIR, encrypted staging space}"
: "${BACKUP_STATUS_FILE:?Set BACKUP_STATUS_FILE}"
[[ -n "${PGSERVICE:-}${PGDATABASE:-}" ]] || die "name the database with PGSERVICE or PGDATABASE"
[[ "$BACKUP_CLIENT" =~ ^[a-zA-Z0-9_-]+$ ]] || die "BACKUP_CLIENT may hold letters, digits, - and _ only"
[[ -d "$BACKUP_WORKDIR" ]] || die "BACKUP_WORKDIR does not exist"
need_tool pg_dump pg_restore psql restic sha256sum
repo_args r2 && r2_repo=$REPO r2_pw=$PASSWORD_FILE
repo_args drive && drive_repo=$REPO drive_pw=$PASSWORD_FILE
check_independent

work=$(mktemp -d "$BACKUP_WORKDIR/alur-backup.XXXXXXXX")
trap 'rm -rf -- "$work"' EXIT

pg_dump --format=custom --no-owner --no-privileges --file="$work/database.dump"
pg_restore --list "$work/database.dump" > "$work/toc.txt"
[[ -s "$work/toc.txt" ]] || die "the dump has no contents"
schema=$(psql -X -At -c "SELECT coalesce(max(version_id), 0) FROM goose_db_version WHERE is_applied" 2>/dev/null || echo unknown)
(cd "$work" && sha256sum database.dump toc.txt > SHA256SUMS)
{
  echo "client=$BACKUP_CLIENT"
  echo "created_at=$(date -u +%FT%TZ)"
  echo "kind=postgres-logical"
  echo "schema_version=$schema"
} > "$work/manifest.txt"

touch "$BACKUP_STATUS_FILE"
failed=0
for dest in r2 drive; do
  if [[ $dest == r2 ]]; then repo=$r2_repo pw=$r2_pw; else repo=$drive_repo pw=$drive_pw; fi
  now=$(date +%s)
  status_set "$BACKUP_STATUS_FILE" "${dest}_last_attempt" "$now"
  if (cd "$work" && restic -r "$repo" --password-file "$pw" backup --quiet --tag "$BACKUP_CLIENT" --tag postgres-logical -- database.dump toc.txt SHA256SUMS manifest.txt); then
    status_set "$BACKUP_STATUS_FILE" "${dest}_last_success" "$now"
    echo "$dest: backup succeeded"
  else
    echo "$dest: backup FAILED" >&2
    failed=1
  fi
done
exit "$failed"
