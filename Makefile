# One entry point for local use and CI. Run from the repository root. Needs Go 1.27.5, Node 26.13.1, pnpm 12.22.0 and PostgreSQL 19.
SHELL := /bin/bash
export GOTOOLCHAIN ?= go1.27.5

SQLC        := go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1
GOVULNCHECK := go run golang.org/x/vuln/cmd/govulncheck@v1.10.0
GOSEC       := go run github.com/securego/gosec/v2/cmd/gosec@v2.30.0
OASDIFF     := go run github.com/oasdiff/oasdiff@v1.41.0
GITLEAKS    := go run github.com/zricethezav/gitleaks/v8@v8.30.1
SYFT        := docker run --rm -e SYFT_CHECK_FOR_APP_UPDATE=false -v /var/run/docker.sock:/var/run/docker.sock anchore/syft:v1.57.2
TRIVY       := docker run --rm -v /var/run/docker.sock:/var/run/docker.sock -v trivy-cache:/root/.cache aquasec/trivy:0.58.1
TEST_DB     ?= postgres://alur:alur@localhost:5433/postgres?sslmode=disable
VERSION     ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo unknown)
COMMIT      ?= $(shell git rev-parse HEAD 2>/dev/null || echo unknown)
LDFLAGS     := -s -w -X alur.work/v2/internal/platform/buildinfo.Version=$(VERSION) -X alur.work/v2/internal/platform/buildinfo.Commit=$(COMMIT)

.PHONY: help tools generate web test build security images image-scan sbom verify db-up db-down locks dev api api-breaking backup-test docs-pin bruno

help:
	@grep -E '^[a-z-]+:' Makefile | cut -d: -f1 | tr '\n' ' '; echo

tools:
	go version; node --version; pnpm --version

generate:
	$(SQLC) generate
	git diff --exit-code -- internal || (echo 'sqlc output is stale: commit the regenerated code'; exit 1)

# The contract is api/openapi.yaml. `make api` regenerates the TypeScript types and fails when
# the committed copy is stale. `make api-breaking BASE=<git ref>` fails on a breaking change
# against the contract as it was at that ref (the last release); a breaking change needs an
# explicit version and migration decision, so it is never merged by accident.
api:
	cd web && pnpm install --frozen-lockfile >/dev/null && pnpm run api
	git diff --exit-code -- web/src/lib/api/schema.d.ts || (echo 'schema.d.ts is stale: commit the regenerated file'; exit 1)

BASE ?= origin/main
api-breaking:
	@if git cat-file -e $(BASE):api/openapi.yaml 2>/dev/null; then \
		git show $(BASE):api/openapi.yaml > .openapi.base.yaml; \
		$(OASDIFF) breaking .openapi.base.yaml api/openapi.yaml --fail-on ERR; \
	else \
		echo "no released contract at $(BASE): nothing to compare yet"; \
	fi

web:
	cd web && pnpm install --frozen-lockfile && pnpm check && pnpm test && pnpm build
	find internal/webui/dist -mindepth 1 ! -name .gitkeep ! -name .gitignore -delete
	cp -a web/build/. internal/webui/dist/

test:
	ALUR_V2_TEST_POSTGRES_URL='$(TEST_DB)' go test -race ./...
	go vet ./...

build: web
	mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags='$(LDFLAGS)' -o bin/alur ./cmd/alur

locks:
	bash scripts/ci/verify-locks.sh

# Source scanners that fail the build.
security:
	$(GOVULNCHECK) ./...
	$(GOSEC) -quiet -severity medium -confidence medium ./...
	$(GITLEAKS) dir --config gitleaks.toml --redact --no-banner .

# The two images that are deployed: the app (one static binary with the web app) and the collaboration server.
images:
	docker build -t alur-v2:$(VERSION) --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) .
	docker build -t alur-collab:$(VERSION) -f collab/Dockerfile collab

# Fails on a HIGH or CRITICAL advisory in either image (operating system packages, Go and Node dependencies).
image-scan: images
	$(TRIVY) image --severity HIGH,CRITICAL --exit-code 1 alur-v2:$(VERSION)
	$(TRIVY) image --severity HIGH,CRITICAL --exit-code 1 alur-collab:$(VERSION)

# A software bill of materials for each image, as CycloneDX. Syft reads the Go modules inside the binary and every Node
# package, which is how it lists far more components than a scanner's own inventory.
sbom: images
	$(SYFT) docker:alur-v2:$(VERSION) -o cyclonedx-json -q > alur-v2.cdx.json
	$(SYFT) docker:alur-collab:$(VERSION) -o cyclonedx-json -q > alur-collab.cdx.json

verify: locks generate api test build security api-breaking

dev:
	APP_ENV=development DATABASE_URL='$(TEST_DB)' go run ./cmd/alur dev

# Writes the Bruno collection (api/bruno) from the contract. A test fails when the committed copy is stale.
bruno:
	go run ./cmd/brunogen

# Checks that the Scalar file at the pinned address still has the hash the docs page demands. Needs the network.
docs-pin:
	bash scripts/ci/check-scalar-pin.sh

# Needs restic and the PostgreSQL 19 client tools on PATH (or RESTIC= and PG_BIN=), so it is not part of verify.
backup-test:
	ALUR_V2_TEST_POSTGRES_URL='$(TEST_DB)' bash backup/test.sh

db-up:
	docker compose up -d --wait db

db-down:
	docker compose down -v
