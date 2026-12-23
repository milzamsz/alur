#!/usr/bin/env bash
# Live editing under load, against the real stack: the Go server on a throw-away PostgreSQL database, the collaboration
# server, and editors connecting through Go's /collab. Usage: e2e/load.sh [pages] [editors] [rounds]
set -euo pipefail
cd "$(dirname "$0")/.."
export GOTOOLCHAIN=go1.27.5
ADMIN="${ALUR_V2_TEST_POSTGRES_URL:-postgres://alur:alur@localhost:5433/postgres?sslmode=disable}"
DB="alur_v2_load_$$"
psql "$ADMIN" -qc "CREATE DATABASE $DB"
LOG="$(mktemp)"; BIN="$(mktemp)"
cleanup() { for p in "${CPID:-}" "${PID:-}"; do if [[ -n "$p" ]]; then kill "$p" 2>/dev/null || true; wait "$p" 2>/dev/null || true; fi; done; rm -f "$BIN"; psql "$ADMIN" -qc "DROP DATABASE IF EXISTS $DB WITH (FORCE)" || true; }
trap cleanup EXIT
(cd collab && pnpm install --frozen-lockfile >/dev/null)
export COLLAB_TOKEN_SECRET="$(head -c 24 /dev/urandom | od -An -tx1 | tr -d " \n")" COLLAB_INTERNAL_SECRET="$(head -c 24 /dev/urandom | od -An -tx1 | tr -d " \n")"
export COLLAB_URL="http://127.0.0.1:18092" COLLAB_MAX_PER_USER=1000
export RATE_LIMIT_API_PER_MINUTE=600000 RATE_LIMIT_AUTH_PER_MINUTE=600000
export DATABASE_URL="${ADMIN%/postgres*}/$DB?sslmode=disable" METRICS_ADDR="127.0.0.1:19091" METRICS_TOKEN="$(head -c 16 /dev/urandom | od -An -tx1 | tr -d " \n")" HTTP_ADDR=":18090" BASE_URL="http://localhost:18090"
for port in 18090 19091 18092; do
  if (exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null; then echo "port $port is already in use"; exit 1; fi
done
go build -o "$BIN" ./cmd/alur
"$BIN" migrate >/dev/null
"$BIN" dev >"$LOG" 2>&1 &
PID=$!
for _ in $(seq 1 40); do curl -sf localhost:18090/healthz >/dev/null && break; sleep 0.5; done
if [[ -n "${COLLAB_IMAGE:-}" ]]; then
  # the collaboration server as the image that would be deployed (docker build -f collab/Dockerfile collab)
  docker rm -f alur-collab-load >/dev/null 2>&1 || true
  docker run -d --rm --name alur-collab-load --network host -e GO_URL="http://localhost:18090" -e COLLAB_PORT=18092 -e COLLAB_INTERNAL_SECRET -e COLLAB_MAX_PER_USER "$COLLAB_IMAGE" >/dev/null
  CPID=
  trap 'docker rm -f alur-collab-load >/dev/null 2>&1 || true; cleanup' EXIT
else
  GO_URL="http://localhost:18090" COLLAB_PORT=18092 node collab/src/main.mjs >>"$LOG" 2>&1 &
  CPID=$!
fi
for _ in $(seq 1 40); do curl -sf localhost:18092/healthz >/dev/null && break; sleep 0.25; done
if [[ -n "${COLLAB_IMAGE:-}" ]]; then sleep 16; echo "container health: $(docker inspect -f '{{.State.Health.Status}}' alur-collab-load)"; fi
BASE_URL="http://localhost:18090" SERVER_LOG="$LOG" node collab/test/load-real.mjs "$@" || { echo "--- server log"; tail -15 "$LOG"; exit 1; }
