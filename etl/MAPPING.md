# Moving data from the first version of Alur

`alur etl` moves data from the first, closed version of Alur into this one. A new installation never needs it. It stays here
because the code is part of the binary and its tests document the rules.

## How it works

1. The old tables are restored into the schema `legacy` of a PostgreSQL 19 database; the new schema is in `public`.
2. `alur etl run` runs the files in `etl/sql` in order, in **one transaction**. It refuses to run when the new schema
   already holds data.
3. The table `etl_report` records, per step, how many rows were read, moved, skipped and repaired: numbers, never content.
4. `alur etl verify` checks the result. Every check must report 0.
5. Rows that have no place in the new schema stay in `legacy` and count as skipped.

```bash
pg_dump "$OLD_URL" --no-owner --no-privileges | psql "$NEW_URL"
psql "$NEW_URL" -c "ALTER SCHEMA public RENAME TO legacy" -c "CREATE SCHEMA public"
alur migrate && alur etl run && alur etl verify     # as the schema owner, MIGRATION_DATABASE_URL
```

The dump brings the extension `pg_trgm` into `legacy`. Before you drop that schema, run
`ALTER EXTENSION pg_trgm SET SCHEMA public`, or the search indexes go with it.

## Rules

| Data | Rule |
|---|---|
| Users | passwords are not moved. Addresses become lowercase; accounts that differ only in case are merged into the oldest |
| Workspaces, members | moved with the same roles; a workspace whose address is not valid here is held back |
| Projects | codes become uppercase; on a clash the oldest keeps it. Features are switched on when they have data |
| States | exactly one default per project; a project without states gets the standard five |
| Work items | identifiers stay the same. A start date after the due date is removed |
| Labels, relations, cycles, modules | names that differ only in case are merged; one relation per pair |
| Pages | the history is kept and the current text becomes the last version. Pages over 1 MiB are held back |
| API and OAuth tokens | keep working. Tokens limited to some projects are not moved, because they would become broader |
| Contributions | amounts stay whole cents and ids are kept |
| Attachments | the files stay where they are; the old storage key becomes the object key |

The SQL files and `etl_test.go` hold the details. The tests use made-up data only.
