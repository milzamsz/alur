# The collaboration server of Alur: Hocuspocus, a small Node process that holds no rules. It asks the Go server who may
# connect and where to load and store a page. Build from the repository root:  docker build -f collab/Dockerfile collab
FROM node:26.13.1-alpine AS deps
WORKDIR /app
RUN npm install -g pnpm@12.22.0
COPY package.json pnpm-lock.yaml .npmrc ./
RUN pnpm install --prod --frozen-lockfile

FROM node:26.13.1-alpine
WORKDIR /app
LABEL org.opencontainers.image.licenses=MIT
# Security fixes for the base system that are newer than the base image; the release scan fails without them.
RUN apk upgrade --no-cache
# Only node runs here. npm and yarn come with the base image and carry packages of their own that image scanners
# flag (brace-expansion, undici); nothing in this image runs them, so they are removed.
RUN rm -rf /usr/local/lib/node_modules /usr/local/bin/npm /usr/local/bin/npx /opt/yarn* /usr/local/bin/yarn*
COPY --from=deps /app/node_modules ./node_modules
COPY package.json ./
COPY src ./src
# Listens on the address it is given; put a proxy with TLS in front, and give it GO_URL and COLLAB_INTERNAL_SECRET.
ENV COLLAB_ADDRESS=0.0.0.0 COLLAB_PORT=8091
USER node
EXPOSE 8091
HEALTHCHECK --interval=15s --timeout=3s --retries=3 CMD wget -qO- http://127.0.0.1:8091/healthz >/dev/null || exit 1
CMD ["node", "src/main.mjs"]
