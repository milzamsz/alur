#!/usr/bin/env bash
# Builds the web app, starts the v2 server on a throw-away database and runs the browser smoke test.
set -euo pipefail
cd "$(dirname "$0")/.."
export GOTOOLCHAIN=go1.27.5
ADMIN="${ALUR_V2_TEST_POSTGRES_URL:-postgres://alur:alur@localhost:5433/postgres?sslmode=disable}"
DB="alur_v2_e2e_$$"
psql "$ADMIN" -qc "CREATE DATABASE $DB"
LOG="$(mktemp)"
BIN="$(mktemp)"
cleanup() { for p in "${CPID:-}" "${PID:-}" "${S3PID:-}" "${MODELPID:-}"; do if [[ -n "$p" ]]; then kill "$p" 2>/dev/null || true; wait "$p" 2>/dev/null || true; fi; done; rm -f "$BIN"; find internal/webui/dist -mindepth 1 ! -name .gitkeep ! -name .gitignore -delete 2>/dev/null || true; psql "$ADMIN" -qc "DROP DATABASE IF EXISTS $DB WITH (FORCE)" || true; }
trap cleanup EXIT
(cd web && pnpm install --frozen-lockfile >/dev/null && pnpm run build >/dev/null)
(cd collab && pnpm install --frozen-lockfile >/dev/null)
export COLLAB_TOKEN_SECRET="$(head -c 24 /dev/urandom | od -An -tx1 | tr -d " \n")" COLLAB_INTERNAL_SECRET="$(head -c 24 /dev/urandom | od -An -tx1 | tr -d " \n")"  # collaborative editing is on
export COLLAB_URL="http://127.0.0.1:18092"  # where Go tells the collaboration server to drop a live document
export RATE_LIMIT_API_PER_MINUTE=60000  # the browser test loads pages far faster than a person; the limits are tested in Go
export OPERATOR_EMAILS="ada@example.com"  # the signed-in person of the smoke test also operates it
export DATABASE_URL="${ADMIN%/postgres*}/$DB?sslmode=disable" METRICS_ADDR="127.0.0.1:19091" METRICS_TOKEN="$(head -c 16 /dev/urandom | od -An -tx1 | tr -d " \n")" HTTP_ADDR=":18090" BASE_URL="http://localhost:18090"
# A bucket for attachments: a small S3 look-alike the browser can reach from the app's origin, so the upload path is real.
node e2e/fake-s3.mjs >>"$LOG" 2>&1 &
S3PID=$!
node e2e/fake-model.mjs >>"$LOG" 2>&1 &
MODELPID=$!
export ANTHROPIC_API_KEY="e2e-model-key" AI_BASE_URL="http://127.0.0.1:18096" # the assistant is on, with a model of our own
export STORAGE_ENDPOINT="http://127.0.0.1:18095" STORAGE_BUCKET="alur" STORAGE_ACCESS_KEY_ID="e2e" STORAGE_SECRET_ACCESS_KEY="e2e-secret"
unset WEB_DIR  # the pages must come from the binary itself
find internal/webui/dist -mindepth 1 ! -name .gitkeep ! -name .gitignore -delete
cp -a web/build/. internal/webui/dist/
for port in 18090 19091; do
  if (exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null; then echo "port $port is already in use: a server from an earlier run is still up"; exit 1; fi
done
go build -o "$BIN" ./cmd/alur
"$BIN" migrate >/dev/null
"$BIN" dev >"$LOG" 2>&1 &   # API and worker in one process, development only
PID=$!
for _ in $(seq 1 40); do curl -sf localhost:18090/healthz >/dev/null && break; sleep 0.5; done
# The collaboration server, reached by the browser through the Go server's /collab.
GO_URL="http://localhost:18090" COLLAB_PORT=18092 node collab/src/main.mjs >>"$LOG" 2>&1 &
CPID=$!
for _ in $(seq 1 40); do curl -sf localhost:18092/healthz >/dev/null && break; sleep 0.25; done
# The API reference loads Scalar from a CDN. Check it only where the CDN can be reached, so that a CI without
# internet does not fail on something outside this project.
if curl -sfI --max-time 8 -o /dev/null https://cdn.jsdelivr.net/npm/@scalar/api-reference@1.85.0/package.json; then E2E_CDN=1; else E2E_CDN=0; echo "note: the CDN is unreachable, so the API reference page is not checked in the browser"; fi
E2E_CDN="$E2E_CDN" NODE_PATH="$(npm root -g)" BASE_URL="http://localhost:18090" SERVER_LOG="$LOG" SHOTS="${SHOTS:-}" node e2e/smoke.mjs || { echo "--- server log"; tail -15 "$LOG"; exit 1; }

kill "$CPID"; wait "$CPID" 2>/dev/null || true; CPID=  # the integration script starts its own, on the same port
# The collaboration server against this Go server: seed, convergence, a read-only guest, restart, revocation.
BASE_URL="http://localhost:18090" SERVER_LOG="$LOG" node collab/test/integration.mjs || { echo "--- server log"; tail -15 "$LOG"; exit 1; }

# After the browser flow the metrics must describe what just happened, and only to the scraper.
M=http://127.0.0.1:19091/metrics
[[ "$(curl -s -o /dev/null -w '%{http_code}' "$M")" == 401 ]] || { echo "metrics are readable without the token"; exit 1; }
# the public address answers /metrics with the app shell (the SPA owns every non-API path), never with metrics
if curl -s "http://localhost:18090/metrics" | grep -q 'alur_build_info'; then echo "metrics are served on the public address"; exit 1; fi
OUT="$(curl -sf -H "Authorization: Bearer $METRICS_TOKEN" "$M")"
for want in 'alur_build_info{' 'alur_jobs{state="completed"}' 'alur_jobs_oldest_runnable_age_seconds' 'alur_db_pool_connections{state="max"}' 'alur_http_requests_total{method="POST",route="/api/v2/workspaces"' 'alur_collector_up{collector="queue"} 1' 'alur_sse_streams '; do
  grep -qF "$want" <<<"$OUT" || { echo "metrics lack: $want"; exit 1; }
done
# Events were delivered by the worker: nothing runnable is left waiting for long.
AGE="$(awk '/^alur_jobs_oldest_runnable_age_seconds /{print $2}' <<<"$OUT")"
awk -v a="$AGE" 'BEGIN { exit !(a < 30) }' || { echo "a job has waited ${AGE}s: the worker is not keeping up"; exit 1; }
curl -sf localhost:18090/version | grep -q '"commit"' || { echo "no /version"; exit 1; }
echo "ok - metrics: token required, not on the public address, queue and requests are described"
