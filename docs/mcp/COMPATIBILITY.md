# MCP compatibility and migration notes

## Catalog 1.15.0 to 1.16.0 (billing removed)

**One tool is gone: `get_billing`.** Alur no longer asks for contributions, so there is nothing to report. A client that
calls it gets the protocol's "unknown tool" error; remove the call. No other tool changed.

* A write tool is no longer refused with `workspace_read_only`: a workspace no longer becomes read-only.

## Catalog 1.13.0 to 1.14.0 (attention queue)

Additive. Nothing was removed and no call that worked before fails now.

* New read tool `get_attention {project}`: the blocked, urgent, overdue, stale and unassigned-started open work items of
  a project, ten per group with totals.
* Work items returned by `list_work_items` / `get_work_item` carry a new boolean `blocked` (an open item blocks it).

## Catalog 1.12.0 to 1.13.0 (plan proposals)

Additive. Nothing was removed and no call that worked before fails now.

* New write tool `propose_plan` and read tool `get_proposal`. An agent proposes a bounded list of non-destructive
  operations on one project; a person previews, selects and applies them in the app (cookie session only). Proposing
  stores the proposal and changes nothing else.

## Catalog 1.11.0 to 1.12.0 (acceptance criteria and starter templates)

Additive. Nothing was removed and no call that worked before fails now.

* New tools `add_criteria`, `update_criterion`, `remove_criterion` and `list_templates`.
* Work items (`list_work_items`, `get_work_item`, writes) carry `criteria_total` and `criteria_done`; `get_work_item`
  also returns `acceptance_criteria`, in order, with who checked each and when. Criteria never block a state change.
* `create_work_item` takes optional `acceptance_criteria` (created with the item) and `template` (name or id).

## Catalog 1.10.0 to 1.11.0 (pages linked to work items)

Additive. Nothing was removed and no call that worked before fails now.

* New tools `link_page`, `unlink_page`, `list_work_item_pages` and `list_page_backlinks`. A page is linked to a work
  item for real (a `work_item_pages` row), not as a web address; the work item's `page_count` counts those links.
* `save_page` takes an optional `work_item` (identifier or id) and links the new or changed page to it in the same
  call. It is checked before anything is written: no edit access to the item, a page of another project (for a new
  page: `project` other than the item's) or a page the caller cannot see refuses the call.
* A page kept before as a web address on a work item is linked for real by the migration when the address names a
  page of the same workspace; the old address stays.

## Catalog 1.9.0 to 1.10.0 (work item metadata and child progress)

Additive. Nothing was removed and no call that worked before fails now.

* `create_work_item`, `update_work_item` and the two batch tools carry out `assignees`, `cycle`, `estimate`,
  `labels` and `modules` (and, on update, `archived`) instead of refusing them. `cycle` and `estimate` now also
  accept text (a name or id, a point label); `cycle` accepts `null` to clear. `update_work_item` gains
  `add_labels` and `remove_labels`. A call that used to be refused with "not supported yet" now succeeds, or fails
  with a `validation_failed` naming the value that matched nothing.
* Every work item (`list_work_items`, `get_work_item`, `sub_items`, and the REST list and get) carries
  `sub_items_total` and `sub_items_done`, the progress of its direct children. Output schemas list both fields as
  required integers.


Catalog contract **1.8.0 → 1.9.0**. Tool names and argument names are unchanged. Nothing was removed from any
response. What changed for a client falls into four groups.

## 1. Stricter input (the only behaviours that can make a working call fail)

Before, a wrongly typed or out-of-range argument was coerced to a zero value or silently replaced, and the call
carried on with an answer the caller did not ask for. Now it is refused with `validation_failed` and the field
named (for example `"fields": {"priorities[1]": "must be one of urgent, high, medium, low, none"}`).

| Call | Before | Now |
|---|---|---|
| `list_work_items` with `limit` 0, or above 200 | silently 50 | refused (`limit`: at least 1 / at most 200) |
| `list_work_items` with `offset` below 0 | silently 0 | refused |
| `priorities`/`state_groups` with an unknown value | no error, usually an empty list | refused, naming the entry |
| An argument of the wrong type (`"limit": "ten"`, `"priority": 5`, `"project": 5`) | read as `0` / `""` | refused |
| An enum argument outside its list (`create_state.group`, `update_module.status`, `post_update.health`, `update_project.visibility`, `add_relation.type`, `search.mode`, …) | refused later by the service, or by the handler | refused by the schema; same error code |
| A batch item with a wrong type or an unknown enum value | carried on with the zero value | that item fails, the others run |
| A deferred argument (`create_work_item.labels`, …) | refused | refused, as before; now also marked "Not available yet" in the description |

What is **still accepted**, because handlers have always read it as "not given": a `null` for an optional
argument, an empty string for an optional enum, `5.0` for an integer.

Callers that keep within what the catalog always said ("1 to 200", the listed values) see no change.

## 2. Behaviour that now matches the description

| Tool | Before | Now |
|---|---|---|
| `list_work_items` across projects | `limit` and `offset` applied to each project; several priorities filtered after the page was cut | one window over all projects; filters applied before it |
| `list_work_items` order across projects | per project, in the order `list_projects` gives (by name), newest first | the same order, now guaranteed and applied globally (project name, project id, newest first) |
| `list_work_items` `query` | title only | title or description, ignoring case |
| `list_work_items` `assigned_to` | `me` only | `me` or a member's e-mail |
| `list_work_items` items | carried each work item's full `description` | no `description` (as the description says); use `get_work_item` |
| `get_work_item` | identifier only | identifier or id |
| `update_work_item`, `add_comment`, `move_work_item`, `add_relation`, `remove_relation`, `add_customer_request`, `list_customer_requests` | identifier only | identifier or id |

A client that read `description` from a *list* is the one place where a field disappears. It is the field the
catalog said was left out; the fix is one `get_work_item` call.

## 3. Additions (a client that ignores unknown fields is unaffected)

* **Work items** (`create_work_item`, `update_work_item`, `get_work_item`, `list_work_items`): every existing
  field keeps its name and meaning (a test checks that every field the REST API returns is in `get_work_item`),
  plus `project`, `project_id`, `project_name`, `state`, `state_group`, `created_at`, `updated_at`,
  `completed_at`, `archived_at`. `get_work_item` also has `sub_items`, `relations`, `comments`,
  `comments_total`.
* **`list_work_items`**: `total`, `limit`, `offset`, `has_more`, `next_offset`, and `missing` when `items` is used.
* **Projects**: `list_projects` and `get_project` have `work_item_counts`; `get_project` has `workflow`.
* **`whoami`**: `server` {`name`, `version`, `commit`, `contract_version`}.
* **Every tool**: `_meta["alur.work/contract_version"]`; most tools: `outputSchema` (11 tools; see the matrix).
* `initialize` reports the build version in `serverInfo.version` (it was always `2.0.0-dev`).
* `move_work_item` keeps its older result shape (`work_item` without the enrichment).

## 4. Annotations

`destructiveHint` is now `true` for `archive_project`, `update_project`, `delete_label`, `delete_module`,
`delete_state`, `remove_relation`; `openWorldHint` is `true` for `invite_member`; `idempotentHint` is set where it
is true. Clients such as Claude and ChatGPT use these to decide when to ask the person first, so a **more
cautious prompt on those six tools is the intended effect**. The server's own approval gate (`approval.go`) is
unchanged and covers the same tools.

## Client migration

* Paging: stop counting. Read `has_more` and continue at `next_offset`; `total` tells how many there are.
* Prefer `state_group` to guessing a group from a state name; prefer `work_item_counts` to listing to count.
* Prefer ids for follow-up calls (`update_work_item`, `add_comment`): they survive a move and a rename.
* Call `get_project` once before filing work: its `workflow` lists the state, label, cycle and module names and
  the people who can be assigned.
* Treat `"Not available yet"` in a description as a promise to refuse: do not send the argument.

## Compatibility for people who change the server

* Adding a write tool needs an entry in `writeEffects` (`internal/mcp/contract.go`); the server will not start
  without one. Adding a read tool needs nothing.
* Refusing an advertised argument: add it to `deferredParams` **and** put "Not available yet" at the start of its
  catalog description. `TestDeferredArgumentsAreMarkedInTheCatalog` fails if one is missing.
* Changing a catalog description or schema: bump `"version"` in `baseline-tools.json` and regenerate the matrix
  rows. `TestContractMatrixListsEveryTool` fails if a tool or a refused argument is missing from the matrix.
* An output schema allows extra properties; adding a field is compatible, removing or retyping one is a contract
  change and a version bump.
