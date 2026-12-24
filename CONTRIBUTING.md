# Contributing to Alur

Bug reports, fixes, translations and documentation are welcome. For a larger feature, open an issue first so we can agree
on the approach before you spend time on it.

By contributing, you agree that your contribution is released under the [MIT License](LICENSE). There is no CLA.

## Set up

Follow the quick start in the [README](README.md). The tests also need `psql`, and the browser test needs Playwright:

```bash
npm install -g playwright@1.63.0
playwright install --with-deps chromium
```

## Check your change

```bash
scripts/ci/local.sh quick     # formatting, vet, Go tests, web and collaboration tests, security scanners
scripts/ci/local.sh           # the same, then the browser end-to-end test
```

CI runs the same checks, except formatting. They use the database at `ALUR_V2_TEST_POSTGRES_URL`, by default the one
`make db-up` starts. Give them a throw-away PostgreSQL 19: they create and drop databases. Without that variable, plain `go test`
**skips** the database tests.

Some files are generated and committed. Regenerate them when you change their source:

| You changed | Run |
|---|---|
| a `queries/*.sql` file or a migration | `make generate` |
| `api/openapi.yaml` | `make api` and `make bruno` |
| the look of a page in the browser snapshots | `UPDATE_SNAPSHOTS=1 e2e/run.sh`, then look at the new pictures |

`make generate` and `make api` stop with an error when they changed a file. Commit the result and run them again.

The browser snapshots were taken on one machine, and fonts render slightly differently on others. If `e2e/run.sh` fails on
a snapshot although you did not change how a page looks, run `CI=1 e2e/run.sh`, which allows the difference as CI does.

## Conventions

- Read [the rules in the architecture guide](docs/architecture.md#rules). The important ones: access checks live only in
  `internal/tenant`, SQL goes through sqlc, and a person without access gets 404.
- Add a test with a behaviour change. A new endpoint needs its entry in `api/openapi.yaml` and a test from another
  workspace.
- Never edit a migration that is already on `main`; add a new one.
- Write interface text in both `web/messages/en.json` and `web/messages/id.json`.
- Do not copy code, icons or text from other products unless the licence allows it in an MIT project. Say where it came
  from in the pull request and in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
- Keep pull requests small, and say what you tested.
