#!/usr/bin/env bash
# Fails when the pinned toolchain, lock files or go.mod drift from the engineering standard.
set -euo pipefail
cd "$(dirname "$0")/../.."
fail=0
check() { if ! grep -q "$2" "$1"; then echo "pin missing in $1: $2"; fail=1; fi; }
check go.mod '^go 1.27.5'
check go.mod 'github.com/jackc/pgx/v5 v5.13.0'
check go.mod 'github.com/pressly/goose/v3 v3.30.2'
check go.mod 'github.com/riverqueue/river v0.51.2'
check go.mod 'github.com/go-chi/chi/v5 v5.5.0'
check web/package.json '"@sveltejs/kit": "3.4.1"'
check web/package.json '"svelte": "5.59.2"'
check web/package.json '"vite": "8.4.0"'
check web/package.json '"@sveltejs/adapter-static": "4.0.1"'
check web/package.json '"typescript": "6.0.3"'
check web/package.json '"openapi-typescript": "7.13.0"'
check web/package.json '"openapi-fetch": "0.17.0"'
check go.mod 'github.com/getkin/kin-openapi v0.153.0'
check go.mod 'github.com/coreos/go-oidc/v3 v3.21.0'
check go.mod 'github.com/modelcontextprotocol/go-sdk v1.8.0'
check go.mod 'github.com/aws/aws-sdk-go-v2 v1.48.2'
check go.mod 'github.com/aws/aws-sdk-go-v2/service/s3 v1.116.2'
check web/package.json '"tailwindcss": "4.3.5"'
check web/package.json '"@inlang/paraglide-js": "3.2.2"'
check web/package.json '"@inlang/plugin-message-format": "4.5.0"'
check web/package.json '"@inlang/plugin-m-function-matcher": "2.3.0"'
check web/package.json '"axe-core": "4.14.0"'
check web/package.json '"zod": "4.6.7"'
check collab/package.json '"@hocuspocus/server": "4.9.0"'
check collab/package.json '"yjs": "13.6.33"'
check collab/Dockerfile 'node:26.13.1'
check collab/Dockerfile 'pnpm@12.22.0'
if grep -E '"[^"]+": "[\^~]' collab/package.json >/dev/null; then echo "collab/package.json has a floating version range"; fail=1; fi
# the translation plugins are read from node_modules, never fetched from a CDN while building
if grep -E '"https?://' web/project.inlang/settings.json | grep -v '\$schema' >/dev/null; then echo "web/project.inlang/settings.json loads a module over the network"; fail=1; fi
check Dockerfile 'node:26.13.1'
check Dockerfile 'pnpm@12.22.0'
check Dockerfile 'golang:1.27.5'
# floating ranges are not allowed in web/package.json dependencies
if grep -E '"[^"]+": "[\^~]' web/package.json >/dev/null; then echo "web/package.json has a floating version range"; fail=1; fi
go mod verify >/dev/null
exit $fail
