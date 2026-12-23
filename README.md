# Alur

Alur is an open-source project and work management app for teams, with a built-in MCP server so AI agents can work in
it too. The server is one Go binary with the web app embedded; it needs PostgreSQL 19 and nothing else to start.

![The board of a project in Alur](docs/images/board.png)

## Features

- **Work items** in list, board, table, calendar and timeline layouts, with sub-items, relations, labels, estimates,
  acceptance criteria, templates, drafts and saved views
- **Planning** with cycles, modules, milestones, initiatives, releases, dashboards and analytics
- **Wiki and project pages**, with version history and live editing by several people at once
- **Intake** forms, customers and their requests, GitHub pull requests, webhooks, and import from CSV, Jira and Plane
- **AI assistant and agents**, using your own model key
- **MCP server** at `/mcp` with OAuth 2.1 or API tokens; sensitive actions wait for a person's approval
- **REST API** described by an OpenAPI 3.1 contract, served with a reference at `/api/docs`
- **English and Indonesian**, light and dark, checked for accessibility

Every feature is in this repository, under the same licence.

## Quick start

You need Docker, Go 1.27.5, Node.js 24 or newer and pnpm 12.22 or newer. From a clone of this repository:

```bash
make db-up                    # PostgreSQL 19 on 127.0.0.1:5433
make web                      # builds the web app into the server
export DATABASE_URL='postgres://alur:alur@localhost:5433/postgres?sslmode=disable'
go run ./cmd/alur migrate     # creates the schema
go run ./cmd/alur dev         # API, web app and worker on http://localhost:8090
```

Open <http://localhost:8090> and enter an e-mail address. There is no password: without a mail server, the sign-in link is
written to the server's log. Open that link, and create your workspace.

`make db-down` stops the database and **deletes its data**. If port 5433 is taken, change it in `compose.yaml` and in
`DATABASE_URL`. Without Docker, `scripts/pg19-from-source.sh` builds PostgreSQL 19 on the same port.

## Documentation

| | |
|---|---|
| [Self-hosting](docs/self-hosting.md) | production setup, every setting, database roles, live editing, monitoring |
| [Architecture](docs/architecture.md) | how the code is laid out and the rules it follows |
| [Threat model](docs/threat-model.md) | trust boundaries, controls and known gaps |
| [Backup and restore](backup/README.md) | encrypted backups to two destinations |
| [MCP tools](docs/mcp/CONTRACT-MATRIX.md) and [compatibility](docs/mcp/COMPATIBILITY.md) | what each tool does and how the contract changed |
| [Environment schema](docs/SECRETS.md) | validating settings with varlock |

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Report a vulnerability privately, as [SECURITY.md](SECURITY.md) explains.

## Licence

[MIT](LICENSE). Third-party components keep their own licences, listed in
[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
