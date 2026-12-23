#!/usr/bin/env bash
# Everything .github/workflows/v2-ci.yml runs, on this machine. Needs PostgreSQL 19 reachable as in
# ALUR_V2_TEST_POSTGRES_URL (default: the local one on port 5433), Go 1.27.5, Node, pnpm, psql, and a global playwright.
#
#   scripts/ci/local.sh           everything
#   scripts/ci/local.sh quick     without the browser end to end (a few minutes shorter)
set -euo pipefail
cd "$(dirname "$0")/../.."
export GOTOOLCHAIN="${GOTOOLCHAIN:-go1.27.5}"
export ALUR_V2_TEST_POSTGRES_URL="${ALUR_V2_TEST_POSTGRES_URL:-postgres://alur:alur@localhost:5433/postgres?sslmode=disable}"
psql "$ALUR_V2_TEST_POSTGRES_URL" -qtc "select 1" >/dev/null 2>&1 || { echo "PostgreSQL is not reachable at ALUR_V2_TEST_POSTGRES_URL: start it (docker compose up -d db, or scripts/pg19-from-source.sh) and run this again"; exit 1; }
step() { printf '\n== %s\n' "$*"; }
step "pins and lock files";            bash scripts/ci/verify-locks.sh
step "gofmt";                          test -z "$(gofmt -l .)" || { gofmt -l .; echo "gofmt: the files above need formatting"; exit 1; }
step "go vet";                         go vet ./...
step "go test -race";                  go test -race -count=1 ./...
step "web: check and unit tests";      (cd web && pnpm install --frozen-lockfile >/dev/null && pnpm check && pnpm test)
step "collab: tests";                  (cd collab && pnpm install --frozen-lockfile >/dev/null && pnpm test)
step "security (govulncheck, gosec, gitleaks)"; make security
if [[ "${1:-}" != "quick" ]]; then
  step "browser end to end";           bash e2e/run.sh
fi
printf '\nall checks passed\n'
