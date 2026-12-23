# Shared checks for the backup scripts. Sourced, not run.

die() { echo "backup: $*" >&2; exit 2; }

# need_tool NAME... fails if a program is missing.
need_tool() { for t in "$@"; do command -v "$t" >/dev/null || die "missing tool: $t"; done; }

# repo_args DESTINATION sets REPO and PASSWORD_FILE for r2 or drive.
# BACKUP_ALLOW_LOCAL=1 lets a repository be a local directory; only the tests set it, because a
# local directory is not an off-site copy.
repo_args() {
  case "$1" in
    r2)
      : "${R2_REPOSITORY:?Set R2_REPOSITORY}" "${R2_PASSWORD_FILE:?Set R2_PASSWORD_FILE}"
      REPO=$R2_REPOSITORY; PASSWORD_FILE=$R2_PASSWORD_FILE
      [[ "$REPO" == s3:https://* || "${BACKUP_ALLOW_LOCAL:-}" == 1 ]] || die "R2_REPOSITORY must be an s3:https:// repository"
      ;;
    drive)
      : "${DRIVE_REPOSITORY:?Set DRIVE_REPOSITORY}" "${DRIVE_PASSWORD_FILE:?Set DRIVE_PASSWORD_FILE}"
      REPO=$DRIVE_REPOSITORY; PASSWORD_FILE=$DRIVE_PASSWORD_FILE
      [[ "$REPO" == rclone:* || "${BACKUP_ALLOW_LOCAL:-}" == 1 ]] || die "DRIVE_REPOSITORY must be an rclone: repository"
      ;;
    *) die "destination must be r2 or drive" ;;
  esac
  [[ -r "$PASSWORD_FILE" ]] || die "cannot read the $1 password file"
}

# The two repositories must not share a key: a leaked or lost key must not open both copies.
check_independent() {
  [[ "$R2_REPOSITORY" != "$DRIVE_REPOSITORY" ]] || die "the two repositories must differ"
  [[ "$R2_PASSWORD_FILE" != "$DRIVE_PASSWORD_FILE" ]] || die "the two repositories need separate password files"
  if cmp -s "$R2_PASSWORD_FILE" "$DRIVE_PASSWORD_FILE"; then die "the two password files hold the same password"; fi
}

# status_set FILE KEY VALUE rewrites the file atomically with that key changed.
status_set() {
  local file=$1 key=$2 value=$3 tmp
  tmp=$(mktemp "$file.XXXXXX")
  { [[ -f "$file" ]] && grep -v "^$key=" "$file" || true; echo "$key=$value"; } | sort > "$tmp"
  mv -- "$tmp" "$file"
}
