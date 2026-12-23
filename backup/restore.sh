#!/usr/bin/env bash
# Restores one snapshot into a NEW directory, checks it, and optionally loads it into an EMPTY database.
#
#   restore.sh r2|drive SNAPSHOT_ID|latest NEW_DIRECTORY [--into-database NAME]
#
# It never overwrites a directory and never loads into a database that already holds tables. The
# database name is passed on purpose: restoring into production is a separate, deliberate decision.
set -euo pipefail
umask 077
here=$(cd "$(dirname "$0")" && pwd)
# shellcheck source=lib.sh
. "$here/lib.sh"

[[ $# == 3 || $# == 5 ]] || die "usage: restore.sh r2|drive SNAPSHOT_ID|latest NEW_DIRECTORY [--into-database NAME]"
dest=$1 snap=$2 dir=$3 target_db=""
if [[ $# == 5 ]]; then [[ $4 == --into-database ]] || die "unknown option $4"; target_db=$5; fi
[[ "$snap" == latest || "$snap" =~ ^[a-fA-F0-9]{8,64}$ ]] || die "give a snapshot id or latest"
need_tool restic sha256sum
[[ -z "$target_db" ]] || need_tool pg_restore psql
repo_args "$dest"
mkdir -- "$dir" || die "the destination directory must not exist"

restic -r "$REPO" --password-file "$PASSWORD_FILE" restore "$snap" --target "$dir" --verify
(cd "$dir" && sha256sum --check --quiet SHA256SUMS) || die "the restored files do not match their checksums"
pg_restore --list "$dir/database.dump" > /dev/null || die "the dump cannot be read"
echo "restored and verified: $(grep -E '^(created_at|schema_version)=' "$dir/manifest.txt" | tr '\n' ' ')"

[[ -n "$target_db" ]] || exit 0
[[ "$target_db" =~ ^[a-zA-Z0-9_]+$ ]] || die "the database name may hold letters, digits and _ only"
tables=$(psql -X -At -d "$target_db" -c "SELECT count(*) FROM information_schema.tables WHERE table_schema NOT IN ('pg_catalog', 'information_schema')") || die "cannot open database $target_db"
[[ "$tables" == 0 ]] || die "database $target_db is not empty ($tables tables); restore into a new empty database"
pg_restore --exit-on-error --no-owner --no-privileges --dbname="$target_db" "$dir/database.dump"
want=$(sed -n 's/^schema_version=//p' "$dir/manifest.txt")
got=$(psql -X -At -d "$target_db" -c "SELECT coalesce(max(version_id), 0) FROM goose_db_version WHERE is_applied")
[[ "$want" == "$got" ]] || die "schema version after restore is $got, the backup says $want"
echo "loaded into $target_db at schema version $got"
