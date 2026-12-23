#!/usr/bin/env bash
# The API reference page loads Scalar from a CDN at a pinned version and demands a hash. This checks that the
# file at that address still has that hash, and prints what to put in internal/server/docs.go if it does not.
set -euo pipefail
cd "$(dirname "$0")/../.."
src=internal/server/docs.go
want=$(sed -n 's/.*scalarSRI *= *"\(.*\)"/\1/p' "$src")
version=$(sed -n 's/.*scalarVersion *= *"\(.*\)"/\1/p' "$src")
[[ -n "$want" && -n "$version" ]] || { echo "cannot read the pin from $src" >&2; exit 2; }
url="https://cdn.jsdelivr.net/npm/@scalar/api-reference@${version}/dist/browser/standalone.js"
got="sha384-$(curl -sf "$url" | openssl dgst -sha384 -binary | openssl base64 -A)"
if [[ "$got" == "$want" ]]; then
  echo "scalar ${version}: the file at the pinned address has the expected hash"
else
  echo "scalar ${version}: the file at the pinned address has hash ${got}, the page demands ${want}" >&2
  exit 1
fi
