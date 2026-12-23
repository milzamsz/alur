# Alur v2: one static binary with the web app embedded, in one small image.
# Build from the repository root:  docker build -t alur-v2 .
# Run the schema migrations first, with the owner role:  docker run --rm -e MIGRATION_DATABASE_URL=... -e DATABASE_URL=... alur-v2 migrate
# Then run two containers from the same image: "server" (API) and "worker" (event delivery).

FROM node:26.13.1-alpine AS web
WORKDIR /web
RUN npm install -g pnpm@12.22.0
COPY web/package.json web/pnpm-lock.yaml web/.npmrc ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm run build
# The licence texts of the packages the web app is built from, for /licenses in the final image.
RUN mkdir -p /licenses/web && cd node_modules/.pnpm && \
    find . -type f \( -iname 'licen[sc]e*' -o -iname 'notice*' \) | tar -cf - -T - | tar -xf - -C /licenses/web

FROM golang:1.27.5-alpine AS server
# A release may pass its version and commit with --build-arg. Without them both come from the git history in the
# build context: git describe --tags --always, and the full commit SHA.
ARG VERSION=
ARG COMMIT=
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
WORKDIR /src
# The go command needs git to stamp the commit into the binary.
RUN apk add --no-cache git
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# The web app is embedded in the binary: copy the built pages in before compiling.
COPY --from=web /web/build /src/internal/webui/dist
RUN git config --global --add safe.directory /src
# Without --build-arg, the version and the commit come from the git history in the build context.
RUN set -eux; \
    commit="${COMMIT:-$(git rev-parse HEAD 2>/dev/null || true)}"; \
    version="${VERSION:-$(git describe --tags --always 2>/dev/null || true)}"; \
    ld="-s -w"; \
    if [ -n "$version" ]; then ld="$ld -X alur.work/v2/internal/platform/buildinfo.Version=$version"; fi; \
    if [ -n "$commit" ]; then ld="$ld -X alur.work/v2/internal/platform/buildinfo.Commit=$commit"; fi; \
    go build -trimpath -ldflags="$ld" -o /out/alur ./cmd/alur
# The licence texts of Go and of every module linked into the binary.
RUN set -eu; mkdir -p /licenses/go/std; cp "$(go env GOROOT)/LICENSE" /licenses/go/std/; \
    go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' ./cmd/alur | sort -u | while read -r path dir; do \
      mkdir -p "/licenses/go/$path"; \
      find "$dir" -maxdepth 1 -type f \( -iname 'licen[sc]e*' -o -iname 'copying*' -o -iname 'notice*' \) -exec cp {} "/licenses/go/$path/" \; ; \
    done; \
    cp LICENSE THIRD_PARTY_NOTICES.md /licenses/

FROM gcr.io/distroless/static-debian12:nonroot
LABEL org.opencontainers.image.licenses=MIT
COPY --from=server /out/alur /alur
COPY --from=web /licenses /licenses
COPY --from=server /licenses /licenses
ENV HTTP_ADDR=:8090 APP_ENV=production
EXPOSE 8090
USER nonroot
HEALTHCHECK --interval=15s --timeout=5s --start-period=20s --retries=3 CMD ["/alur", "healthcheck"]
ENTRYPOINT ["/alur"]
CMD ["server"]
