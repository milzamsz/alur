#!/usr/bin/env bash
# An active ZAP scan of the API generated from the contract, as a signed-in caller, so the endpoints are exercised for real
# and not only as far as a 401. Point it at a throw-away copy of the server: the scan creates, changes and deletes data.
#
#   scripts/zap-authenticated.sh http://localhost:8090 bearer pat_xxxxx [minutes]
#       a workspace API token on every request: the workspace endpoints (the token's workspace must be called acme, the slug the
#       contract's examples use, and have a project ALUR)
#   scripts/zap-authenticated.sh http://localhost:8090 cookie 'alur_session=...' <csrf token> [minutes]
#       a browser session: the operator and token endpoints too (the person must be an operator)
#
# Needs docker and python3 with PyYAML. Two things were found the hard way:
#  - the credentials are added from a hook once ZAP is running. Adding them with -z replacer options makes ZAP import three
#    URLs instead of ninety-six and send the server nothing;
#  - the contract given to ZAP leaves out POST /auth/logout: with a session it ends the session during the import, and
#    every later request is a 401.
set -euo pipefail
target="${1:?the address of the server}"; mode="${2:?bearer or cookie}"
work="$(mktemp -d)"; chmod 777 "$work"; trap 'rm -rf "$work"' EXIT
case "$mode" in
  bearer)
    token="${3:?an API token}"; minutes="${4:-8}"
    rules="zap.replacer.add_rule(description='bearer', enabled='true', matchtype='REQ_HEADER', matchstring='Authorization', matchregex='false', replacement='Bearer ${token}')" ;;
  cookie)
    cookie="${3:?the session cookie}"; csrf="${4:?the CSRF token of that session}"; minutes="${5:-8}"
    rules="zap.replacer.add_rule(description='cookie', enabled='true', matchtype='REQ_HEADER', matchstring='Cookie', matchregex='false', replacement='${cookie}')
    zap.replacer.add_rule(description='csrf', enabled='true', matchtype='REQ_HEADER', matchstring='X-CSRF-Token', matchregex='false', replacement='${csrf}')" ;;
  *) echo "the second argument is bearer or cookie"; exit 2 ;;
esac
cat >"$work/hook.py" <<PY
def zap_started(zap, target):
    ${rules}
PY
python3 - "$(dirname "$0")/../api/openapi.yaml" "$work/contract.yaml" <<'PY'
import sys, yaml
spec = yaml.safe_load(open(sys.argv[1]))
spec["paths"].pop("/api/v2/auth/logout", None)
yaml.safe_dump(spec, open(sys.argv[2], "w"), sort_keys=False)
PY
docker run --rm --network host -v "$work:/zap/wrk:rw" ghcr.io/zaproxy/zaproxy:stable \
  zap-api-scan.py -t /zap/wrk/contract.yaml -O "$target" -f openapi -I -T "$minutes" --hook=/zap/wrk/hook.py >"$work/zap.out" 2>&1 || true
grep -E "^(FAIL-NEW|WARN-NEW|Number of Imported|Total of)|Number of Imported URLs" "$work/zap.out" || { echo "ZAP did not finish:"; head -20 "$work/zap.out"; exit 1; }
