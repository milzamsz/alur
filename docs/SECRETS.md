# Environment variables and secrets (varlock)

`.env.schema` lists every variable the Go server reads in `internal/platform/config/config.go`:
its type, and whether it is a secret. It holds no values, and every variable is treated as a
secret unless it is marked `@public`.

- `npm install --ignore-scripts` then `npm run env:check` validates the current environment
  against the schema. A `COLLAB_*` secret under 32 characters, an `OIDC_NAME` that is not
  lowercase, an unknown `APP_ENV`, or an `OPERATOR_REQUIRE_MFA` other than 0 or 1 fails. Sensitive
  values are masked in the output.
- `npm run env:scan` fails if a loaded secret appears in tracked files. It matches whole values
  it has loaded, so it adds to `gitleaks` and does not replace it.
- Local values go in an untracked `.env.local`. The server itself reads only its environment, never this file.
- When `config.go` reads a new variable, add it to `.env.schema`. The schema was checked against
  the loader: every `getenv("…")` name there is present.

varlock is pinned exactly. Set `DO_NOT_TRACK=1` to keep its telemetry off. The root `package.json`
exists only for this tool; the app itself is Go and `web/`.
