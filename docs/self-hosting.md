# Self-hosting Alur

An installation has these parts:

| Part | Needed | What it does |
|---|---|---|
| PostgreSQL 19 or newer | yes | all data, and the job queue |
| `alur server` | yes | API and web app, port 8090 |
| `alur worker` | yes | notifications, webhooks, scheduled agents, clean-up. **Without it nobody is notified** |
| a proxy with TLS | yes | HTTPS in front of the server |
| an SMTP relay | yes | sign-in links: there are no passwords |
| `alur-collab` | no | live editing of pages by several people |
| an S3-compatible bucket | no | attachments. Without it they answer 503 and everything else works |

`APP_ENV=production` is strict on purpose. The server refuses to start without SMTP, without `CLIENT_IP_HEADER`, or when
a database URL does not use `sslmode=verify-full`, so PostgreSQL needs a certificate that the containers trust. With a
private certificate authority, mount its certificate and add `&sslrootcert=/path/ca.pem` to the URLs. For a private
trial, use `APP_ENV=development` with `alur dev`, and do not expose it to the internet.

## Install

1. Build the images from a clone of this repository:

   ```bash
   docker build -t alur .
   docker build -t alur-collab -f collab/Dockerfile collab
   ```

2. Create the database `alur`, then its three roles, as a superuser. Choose three passwords. `ADMIN_URL` must connect to
   the new `alur` database, not to `postgres`: the script changes the database it is connected to.

   ```bash
   psql "$ADMIN_URL" -v migrator_password="'...'" -v app_password="'...'" -v worker_password="'...'" \
     -v dbname=alur -f deploy/db-roles.sql
   ```

   | Role | Used by | May do |
   |---|---|---|
   | `alur_migrator` | `alur migrate` | owns the schema |
   | `alur_app` | `alur server` | read and write data, no schema changes |
   | `alur_worker` | `alur worker` | the same, as a separate role |

3. Put the settings in a file such as `alur.env`, readable only by you:

   ```bash
   APP_ENV=production
   BASE_URL=https://alur.example.com
   DATABASE_URL=postgres://alur_app:...@db.example.com:5432/alur?sslmode=verify-full
   CLIENT_IP_HEADER=X-Forwarded-For
   SMTP_HOST=smtp.example.com
   SMTP_USER=...
   SMTP_PASSWORD=...
   SMTP_FROM=Alur <no-reply@example.com>
   ```

4. Create the schema, then start the server and the worker. Give `migrate` the migrator's URL and the worker its own:

   ```bash
   docker run --rm --env-file alur.env -e MIGRATION_DATABASE_URL='postgres://alur_migrator:...' alur migrate
   docker run -d --name alur-server --env-file alur.env -p 127.0.0.1:8090:8090 alur server
   docker run -d --name alur-worker --env-file alur.env -e DATABASE_URL='postgres://alur_worker:...' --no-healthcheck alur worker
   ```

5. Point the proxy at port 8090. Let WebSockets through on `/collab`, do not buffer `/api/v2/workspaces/*/events`, and do
   not forward `/internal/`.

Check `GET /readyz`, then sign in. Whoever creates a workspace owns it.

To keep strangers out of a private server, set `SIGNUP=invite`, and put your own address in `OPERATOR_EMAILS` so that you can
make the first account. Everyone else needs an invitation to a workspace.

## Upgrade

Back up, build the new image, run `migrate` with it, then restart the server and the worker. A server refuses to start on a
schema that does not match its build. Migrations are not reversed by starting an older image: to go back, restore the
backup.

## Settings

All settings are environment variables. [`.env.schema`](../.env.schema) lists them with their types.

| Variable | Meaning |
|---|---|
| `APP_ENV` | `development` (default), `test` or `production`. The image sets `production` |
| `HTTP_ADDR` | address to listen on, default `:8090` |
| `BASE_URL` | the public address. Used in e-mails, OAuth redirects and the CSRF check |
| `DATABASE_URL` | required; the runtime role |
| `MIGRATION_DATABASE_URL` | the schema owner, for `alur migrate`. In production it must be a different role |
| `CLIENT_IP_HEADER` | where the caller's address is found, for rate limits: a header your proxy sets (`CF-Connecting-IP`, `X-Forwarded-For`), or `remote` for the connection's address. Name a header only if the server cannot be reached except through that proxy, because anyone else could forge it |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASSWORD`, `SMTP_FROM` | mail relay. Port 465 uses TLS from the start, others STARTTLS; default 587. Without a host, in development, sign-in links go to the log |
| `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` | Google sign-in. Redirect URI: `BASE_URL/api/v2/auth/google/callback` |
| `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET` | GitHub sign-in. Callback: `BASE_URL/api/v2/auth/github/callback` |
| `OIDC_ISSUER`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET` | sign-in through an OpenID Connect provider; set all three |
| `OIDC_NAME` | the provider's name in URLs and stored identities, default `casdoor`. Do not change it once people have signed in |
| `OIDC_ALLOW_UNVERIFIED_EMAIL` | `true` accepts an account whose address the provider does not say is verified. Off by default |
| `OIDC_MFA_CLAIM` | the claim that says a second factor was used, default `amr`. For Casdoor: `preferredMfaType` |
| `STORAGE_ENDPOINT`, `STORAGE_BUCKET`, `STORAGE_ACCESS_KEY_ID`, `STORAGE_SECRET_ACCESS_KEY`, `STORAGE_REGION` | a **private** S3-compatible bucket; the first four go together. Region defaults to `auto` |
| `ATTACHMENT_MAX_BYTES` | the largest file, default 25 MiB |
| `ANTHROPIC_API_KEY`, `AI_MODEL`, `AI_BASE_URL` | the model of the assistant for the whole installation. Workspaces can also add their own provider in the app |
| `COLLAB_URL`, `COLLAB_TOKEN_SECRET`, `COLLAB_INTERNAL_SECRET` | live editing, see below |
| `RATE_LIMIT_API_PER_MINUTE`, `RATE_LIMIT_AUTH_PER_MINUTE`, `RATE_LIMIT_MCP_PER_MINUTE` | defaults 600, 20 and 300. They count per server process |
| `METRICS_ADDR`, `METRICS_TOKEN` | Prometheus metrics on their own address. The token is required unless the address is loopback |
| `BACKUP_STATUS_FILE` | the file `backup/backup.sh` writes, to show the age of backups in the metrics |
| `SIGNUP` | `open` (default): anyone who can reach the server can make an account. `invite`: only people invited to a workspace, and the addresses in `OPERATOR_EMAILS`. Accounts that exist keep working |
| `OPERATOR_EMAILS` | comma-separated addresses that may open `/operator` |
| `OPERATOR_REQUIRE_MFA` | operators must sign in with a second factor. On by default in production |
| `OPERATOR_BREAKGLASS_UNTIL` | sets that rule aside until a time at most 24 hours away, for an emergency. Every use is recorded in `operator_audit` |
| `BILLING_ENFORCE` | `1` makes a workspace without a contribution read-only after its trial and grace period. **Off by default**: leave it off to use Alur without billing |
| `PAYSSION_API_KEY`, `PAYSSION_SECRET_KEY`, `PAYSSION_PM_ID` | contributions through Payssion; callback `POST /webhooks/payssion`. Without keys an operator confirms contributions by hand |
| `PAYSSION_SANDBOX`, `PAYSSION_BASE_URL` | for tests; refused in production |
| `PUBLIC_SITE_ORIGINS` | sites that may read the public funding totals from a browser |
| `WEB_DIR` | development only: serve the web app from this folder instead of the binary |

### Attachments

The browser uploads straight to the bucket, so the bucket needs a CORS rule: allow `PUT`, `GET` and `HEAD` from your
`BASE_URL` with any header, and expose `Content-Disposition` and `ETag`. Files are only reachable through links signed for
five minutes, after an access check.

When a workspace, a purged work item or an assistant conversation is deleted, its files stay in the bucket for 7 days. Then
`alur worker`, which looks once an hour, deletes them for good. Give the worker the same `STORAGE_*` variables as the server:
without them, or while the bucket cannot be reached, the files wait. A file that someone removes by itself goes at once.

- **Never run a copy of the database with the bucket of the original.** Deleting a workspace in the copy would delete the
  real files. See also [restoring a backup](../backup/README.md#restore-for-real).
- If the bucket keeps old versions of its objects, add a lifecycle rule that removes them, or deleted files stay there.
- A database backup can bring back work whose files are gone: always when they were removed one by one since, and when the
  backup is older than 7 days also when they went with a workspace, a work item or a conversation.

### Live editing

Generate two different secrets of at least 32 characters. Give the server `COLLAB_TOKEN_SECRET`,
`COLLAB_INTERNAL_SECRET` and `COLLAB_URL` (where it reaches the collaboration server). Give the collaboration server the
same `COLLAB_INTERNAL_SECRET`, and `GO_URL` (where it reaches Alur). Browsers connect through `/collab` on the main server,
so the collaboration server needs no public address.

```bash
docker run -d --name alur-collab -e GO_URL=http://alur-server:8090 -e COLLAB_INTERNAL_SECRET=... alur-collab
```

The containers must share a Docker network to reach each other by name.

### Operators

Operators see installation-wide funding and adoption numbers; the role gives no access to workspaces. In production they
need a second factor, which only an OpenID Connect provider can prove. Set up the provider and enrol the person there
first, then add the address to `OPERATOR_EMAILS` and restart.

## Monitoring

`/healthz` checks the process and the database, `/readyz` also the database version, and `/version` names the running
build. [`deploy/alerts.yml`](../deploy/alerts.yml) holds Prometheus alert rules. Set up [backups](../backup/README.md)
before real use.

### Service down

Check the server and the worker separately, then `GET /readyz`, then the logs. Do not restore a backup before you know the
cause.

### Worker stalled

Events wait in the `river_job` table and nothing is lost. Look at the worker's log and restart it; delivery continues where
it stopped.

### Backup failing

Read the status file: it has the last attempt and the last success of each destination. Run `restic snapshots` on the
failing one before you try again, because the snapshot may exist after all.
