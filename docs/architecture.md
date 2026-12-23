# Architecture

Alur is a modular monolith: one Go binary, one PostgreSQL database, a static web app embedded in the binary, and an
optional Node process for live editing.

| Path | What is there |
|---|---|
| `cmd/alur` | the commands: `server`, `worker`, `dev` (both, for development), `migrate`, `etl`, `healthcheck` |
| `db/migrations` | the schema, as goose migrations |
| `internal/platform` | configuration, HTTP helpers, database, mail, storage, metrics, the outbox |
| `internal/tenant` | who may do what: the only place that compares roles |
| `internal/<module>` | one folder per part of the product, such as `workitems`, `planning`, `knowledge`, `billing` |
| `internal/server` | joins the modules into one router, and holds the API tests |
| `internal/mcp`, `internal/oauthmcp` | the MCP server and its OAuth 2.1 sign-in |
| `api/openapi.yaml` | the API contract |
| `web` | the SvelteKit app (Svelte 5, TypeScript, Tailwind CSS 4, shadcn-svelte) |
| `collab` | the live-editing server (Hocuspocus). It holds no rules and asks the Go server about every access |
| `etl` | moves data from the closed first version of Alur. New installations do not need it |

A module has `queries/*.sql`, the code sqlc generates from them in `<module>db/`, `service.go` with the rules, and
`http.go` with the routes.

## Rules

1. All SQL goes through sqlc.
2. All access checks go through `internal/tenant`. Handlers and services never compare roles themselves.
3. A person without access gets `404 not_found`, not `403`, so the answer does not reveal that something exists.
4. A change and its audit entry or event are written in one transaction, with `db.Tx`.
5. Every module has tests from another workspace and for each role, guests included.

## API contract

`api/openapi.yaml` is the source of truth. The tests in `internal/server` check every real response against it, and an
endpoint missing from both the contract and `api/undocumented-routes.txt` fails a test. That list may only get shorter. The
TypeScript types in `web/src/lib/api/schema.d.ts` and the Bruno collection in `api/bruno` are generated from the contract.
`make api-breaking BASE=<git ref>` fails on a breaking change since that ref.

- **Lists that change** (work items, audit log, notifications) use an opaque cursor: send `limit`, then `cursor` with the
  `next_cursor` of the page before. The MCP tool `list_work_items` uses `offset` instead.
- **Rate limits** answer 429 with `Retry-After`. The counters live in the process, so each server counts for itself.
- **The MCP tools** are described in `internal/mcp/baseline-tools.json`; see [the matrix](mcp/CONTRACT-MATRIX.md).

## Events

A change writes a row to `outbox_events` in its own transaction. `alur worker` delivers it through
[River](https://riverqueue.com) to the inbox, webhooks and agents. Browsers learn about changes from Server-Sent Events at
`GET /api/v2/workspaces/{ws}/events`, which says *what* changed, by id and never with content, and only to people who may
see it. A browser that reconnects sends `Last-Event-ID` and receives what it missed, or a `resync` when that is too much.

## Web app

- `src/lib/api.ts` is the only API client. No token or account data goes into `localStorage`.
- Forms use `createForm` in `src/lib/forms`: a Zod schema for quick feedback, with the server's answer shown on the right
  field.
- Text lives in `web/messages/en.json` and `id.json`, compiled by Paraglide. A test fails when a key is missing in one
  language, empty or unused.
- The page carries a strict content security policy: scripts only from its own origin, no `eval`.
- The browser test checks each screen it visits with axe against WCAG 2.1 A and AA, in light, dark and at 390 px.

## Live editing

The browser asks Go for a token that lasts two minutes and opens a WebSocket on `/collab`, which Go passes on. The
collaboration server confirms the token with Go, loads and stores the page through Go, and closes a connection whose access
was taken away.
