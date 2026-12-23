#!/usr/bin/env bash
# Applies the retention policy to ONE destination. It only prints what it would remove unless --apply
# is given, and it never touches both repositories in one run, so a wrong policy cannot empty both copies.
#
#   forget.sh r2|drive [--apply]
#
# Policy (override with KEEP_DAILY, KEEP_WEEKLY, KEEP_MONTHLY): 30 daily, 8 weekly, 12 monthly.
set -euo pipefail
umask 077
here=$(cd "$(dirname "$0")" && pwd)
# shellcheck source=lib.sh
. "$here/lib.sh"

[[ $# == 1 || ( $# == 2 && $2 == --apply ) ]] || die "usage: forget.sh r2|drive [--apply]"
need_tool restic
repo_args "$1"
mode=--dry-run; [[ "${2:-}" == --apply ]] && mode=--prune
exec restic -r "$REPO" --password-file "$PASSWORD_FILE" forget "$mode" \
  --group-by host,tags --keep-daily "${KEEP_DAILY:-30}" --keep-weekly "${KEEP_WEEKLY:-8}" --keep-monthly "${KEEP_MONTHLY:-12}"
