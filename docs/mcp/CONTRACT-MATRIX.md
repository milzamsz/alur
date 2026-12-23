# MCP contract parity matrix

Catalog contract version **1.15.0** (`internal/mcp/baseline-tools.json`), 66 tools: 57 implemented, 9 not built (the
GitHub, agent and triage tools, which the server deliberately does not list until they exist).

This table is generated from the catalog and the Go tables in `internal/mcp/contract.go` and `outputs.go`; the
tests in `internal/mcp/contract_test.go` and `internal/server/mcp_contract_test.go` keep the contract honest
(see "How it is kept true"). A hand-written row is only the *Notes* column.

## Legend

| Column | Meaning |
|---|---|
| Status | *Implemented*: every advertised argument is carried out. *Partial*: some advertised arguments or values are refused by name. *Not implemented*: not listed by the server. |
| Refused by name | Advertised arguments the server answers with a `validation_failed` error naming the argument ("not supported yet"). The catalog marks each of them "Not available yet" in its description, so a model reading the schema is told before it tries. They are never accepted and ignored. |
| Annotations | The MCP tool annotations the server sends: `readOnlyHint`, `destructiveHint`, `idempotentHint`, `openWorldHint`. |
| Output schema | Whether the tool advertises an `outputSchema` and the server checks every result against it. |

## Annotation policy

* **read-only**: the tool reads; it is never destructive and never reaches outside the workspace.
* **destructive**: it deletes data, hides it (archive), or changes who can see it (`update_project`). Edits that
  the activity or page history can put back (a title, a state, a page text, an identifier after a move) are *not*
  destructive.
* **idempotent**: repeating the call with the same arguments changes nothing more.
* **open-world**: the tool reaches people or systems outside the workspace. Only `invite_member` does today (it
  sends e-mail to a third party).
* Every tool states all of these explicitly. The spec's default for `destructiveHint` is `true`, so leaving it
  unset would flag every write tool as destructive. A new write tool cannot be registered without a decision:
  `TestEveryToolHasItsAnnotationsDecided` and the server's start-up refuse it.

## Matrix

| Tool | Access | Status | Advertised arguments | Refused by name (not available yet) | Annotations | Output schema | Notes |
|---|---|---|---|---|---|---|---|
| `add_comment` | write | Implemented | `body`, `work_item` | — | non-destructive | no | Accepts an identifier or a UUID. |
| `add_criteria` | write | Implemented | `items`, `work_item` | — | non-destructive | yes | **Catalog 1.12.0.** Appends acceptance criteria (at most 500 characters each, 50 per item). Needs edit access to the item. Returns the criteria added and all of them. |
| `add_customer_request` | write | Implemented | `body`, `customer_id`, `important`, `module_id`, `work_item` | — | non-destructive | no |  |
| `add_relation` | write | Implemented | `other`, `type`, `work_item` | — | non-destructive, idempotent | no | Accepts an identifier or a UUID for `work_item`; `type` `relates` is stored as `relates_to`. |
| `archive_project` | write | Implemented | `confirm`, `project` | — | destructive, idempotent | no | Needs `confirm: true` and a person's approval. |
| `comment_on_pull_request` | write | Not implemented | `body`, `line`, `number`, `path`, `repository`, `side` | — | non-destructive, open-world | no |  |
| `create_cycle` | write | Implemented | `description`, `end_date`, `name`, `project`, `start_date` | — | non-destructive | no |  |
| `create_cycles` | write | Implemented | `count`, `first_start_date`, `length_days`, `name_prefix`, `project` | — | non-destructive | no |  |
| `create_label` | write | Partial | `color`, `group`, `name`, `parent`, `project` | `group`, `parent` | non-destructive | no | `group` and `parent` are refused. |
| `create_milestone` | write | Implemented | `description`, `module`, `name`, `project`, `target_date`, `work_items` | — | non-destructive | no |  |
| `create_module` | write | Partial | `description`, `lead`, `name`, `project`, `start_date`, `target_date` | `lead`, `start_date`, `target_date` | non-destructive | no | `lead`, `start_date`, `target_date` are refused. |
| `create_state` | write | Implemented | `color`, `group`, `name`, `project` | — | non-destructive | no |  |
| `create_work_item` | write | Implemented | `acceptance_criteria`, `assignees`, `cycle`, `description`, `due_date`, `estimate`, `labels`, `modules`, `parent`, `priority`, `project`, `start_date`, `state`, `template`, `title` | — | non-destructive | yes | **Catalog 1.12.0:** `acceptance_criteria` (texts, created with the item in one transaction) and `template` (name or id from `list_templates`: fills the title when none is given, goes before a given description with a blank line between, fills the priority when none is given). **Catalog 1.10.0.** Returns the enriched work item. `labels` and `modules` take names or ids, `assignees` emails or ids (or `me`), `cycle` a name or id, `estimate` a point's id, label or value. Everything is resolved and checked before the item is created; an unknown value is a `validation_failed` naming the argument and the value, and nothing is written. Each part is set by the service REST uses. |
| `create_work_items` | write | Implemented | `items`, `project` | — | non-destructive | yes | Each item is validated against `create_work_item`; a bad item fails alone. |
| `decide_intake` | write | Not implemented | `action`, `comment`, `duplicate_of`, `priority`, `snooze_until`, `until_activity`, `work_item` | — | non-destructive | no |  |
| `decide_triage_suggestion` | write | Not implemented | `accept`, `suggestion` | — | non-destructive | no |  |
| `delegate_work_item` | write | Not implemented | `agent`, `instructions`, `work_item` | — | non-destructive | no |  |
| `delete_label` | write | Implemented | `label`, `project` | — | destructive, idempotent | no | Needs a person's approval. |
| `delete_module` | write | Implemented | `module`, `project` | — | destructive, idempotent | no | Needs a person's approval. |
| `delete_state` | write | Implemented | `project`, `state` | — | destructive, idempotent | no | Needs a person's approval. |
| `get_attention` | read | Implemented | `project` | — | read-only | yes | **Catalog 1.14.0.** What needs a look in a project, in five groups of at most ten open items each with the group total: `blocked` (a `blocked_by` relation to an item that is still open; `blockers` lists their identifiers), `urgent` (urgent or high, not blocked), `overdue` (due before today), `stale` (started, not updated for 14 days) and `unassigned_started`. Plain rules, no scores. A blocker in a project the caller cannot see does not count. Anyone who can see the project may read it. |
| `get_billing` | read | Implemented | — | — | read-only | no | Workspace owners only. |
| `get_cycle_report` | read | Implemented | `cycle`, `project` | — | read-only | no |  |
| `get_page` | read | Implemented | `page_id` | — | read-only | no |  |
| `get_project` | read | Implemented | `project` | — | read-only | yes | Returns `work_item_counts` and `workflow` (states with group, labels, cycles and modules with progress, assignable members). |
| `get_proposal` | read | Implemented | `proposal_id` | — | read-only | yes | **Catalog 1.13.0.** A plan proposal: status, the operations with before/after for updates and `stale` (the target changed since), and once applied the result (identifiers and page ids created). Only someone who can edit the project may read it; for anyone else it is `not_found`. |
| `get_pull_request_diff` | read | Not implemented | `max_bytes`, `number`, `repository` | — | read-only | no |  |
| `get_triage_suggestions` | read | Not implemented | `work_item` | — | read-only | no |  |
| `get_work_item` | read | Implemented | `work_item` | — | read-only | yes | Accepts an identifier or a UUID; returns state name and group, timestamps, sub-items, relations and comments as the description promises. **Catalog 1.12.0:** also `acceptance_criteria` (in order) and `criteria_total` / `criteria_done`. **Catalog 1.15.0:** also `child_progress` (eligible direct children: `total` and `completed`, `ratio` when `total` is over 0). |
| `get_workspace` | read | Implemented | — | — | read-only | yes |  |
| `invite_member` | write | Implemented | `email`, `role` | — | non-destructive, open-world | no | Needs a person's approval; sends e-mail to a third party (open-world). |
| `link_page` | write | Implemented | `page_id`, `work_item` | — | non-destructive, idempotent | yes | **Catalog 1.11.0.** Needs edit access to the item and view access to the page, which must be in the item's project or in the wiki (other project: `validation_failed` on `page_id`; not visible: not found). Linking twice returns the same link. |
| `list_activity` | read | Implemented | `cursor`, `limit` | — | read-only | no |  |
| `list_agents` | read | Not implemented | — | — | read-only | no |  |
| `list_customer_requests` | read | Implemented | `customer_id`, `important`, `module_id`, `work_item` | — | read-only | no |  |
| `list_milestones` | read | Implemented | `module`, `project` | — | read-only | no |  |
| `list_page_backlinks` | read | Implemented | `page_id` | — | read-only | yes | **Catalog 1.11.0.** Work items linked to a page; only items of projects the caller can see, never a count of hidden ones. |
| `list_pages` | read | Implemented | `project` | — | read-only | no |  |
| `list_templates` | read | Implemented | `project` | — | read-only | yes | **Catalog 1.12.0.** The project's work item templates; any name or id can be given as `template` to `create_work_item`. |
| `list_work_item_pages` | read | Implemented | `work_item` | — | read-only | yes | **Catalog 1.11.0.** Pages linked to a work item that the caller can see; archived pages are listed with `archived: true`. |
| `list_projects` | read | Implemented | — | — | read-only | yes | Returns `work_item_counts` (total, open, by state group) per project. |
| `list_pull_requests` | read | Not implemented | `repository`, `scope`, `state` | — | read-only | no |  |
| `list_updates` | read | Partial | `initiative`, `module`, `project`, `tab` | `initiative` | read-only | no | Only the `recent` tab; `for_me` and `popular` are refused. |
| `list_work_items` | read | Partial | `assigned_to`, `cycle`, `filter`, `intake`, `items`, `limit`, `module`, `offset`, `parent`, `priorities`, `project`, `query`, `state_groups` | `filter`, `intake` | read-only | yes | `state_groups`, `cycle`, `module`, `parent`, `items`, `assigned_to` (me or email) and `priorities` (any number) now work; pagination is one window over all projects; descriptions are left out as advertised. `filter` and `intake` are refused. |
| `list_workspaces` | read | Implemented | — | — | read-only | yes |  |
| `move_work_item` | write | Implemented | `include_sub_items`, `project`, `work_item` | — | non-destructive | no | Accepts an identifier or a UUID. Result keeps the older `WorkItem` shape. |
| `post_update` | write | Partial | `body`, `health`, `initiative`, `module`, `project` | `initiative` | non-destructive | no | `initiative` is refused. |
| `propose_plan` | write | Implemented | `assumptions`, `new_labels`, `operations`, `project`, `source_idea`, `summary`, `title` | — | non-destructive | yes | **Catalog 1.13.0.** Stores a proposal and writes nothing else: a person previews it in the app, picks operations and applies them in one transaction under their own name (a token cannot apply). Operations: `create_work_item`, `update_work_item`, `add_relation`, `link_page`, `create_page`, `add_criteria`; anything else (delete, archive, visibility, members, billing, publishing) is a `validation_failed` naming the operation. At most 100 operations and 256 KiB. Everything is validated first (existence, the token user's right to edit the project, refs and dependencies, labels, states, pages); a bad proposal is not stored. Returns `proposal_id`, `url` and a preview. |
| `query_insight` | read | Partial | `date`, `filter`, `from`, `measure`, `projects`, `q`, `segment`, `slice`, `to`, `unit`, `view` | `filter`, `view` | read-only | no | `unit: points` is refused; `view` and `filter` are refused. |
| `remove_criterion` | write | Implemented | `criterion_id`, `work_item` | — | destructive, idempotent | yes | **Catalog 1.12.0.** Deletes one criterion; the others keep their order. |
| `remove_relation` | write | Implemented | `other`, `type`, `work_item` | — | destructive, idempotent | no | Accepts an identifier or a UUID for `work_item`. |
| `rename_workspace` | write | Implemented | `name` | — | non-destructive, idempotent | no |  |
| `restore_project` | write | Implemented | `project` | — | non-destructive, idempotent | no |  |
| `save_page` | write | Implemented | `content`, `page_id`, `project`, `title`, `work_item` | — | non-destructive | no | Replaces the text; the previous text stays in the page history. **Catalog 1.11.0:** `work_item` also links the new or changed page to that item (checked before anything is written). |
| `search` | read | Partial | `mode`, `query` | — | read-only | no | Only `keyword` mode; `semantic` and `hybrid` are refused. |
| `submit_pull_request_review` | write | Not implemented | `body`, `event`, `number`, `repository` | — | non-destructive, open-world | no |  |
| `unlink_page` | write | Implemented | `page_id`, `work_item` | — | destructive, idempotent | yes | **Catalog 1.11.0.** Removes only the link; the page and the item are untouched. A page that is not linked is not found. |
| `update_criterion` | write | Implemented | `criterion_id`, `done`, `text`, `work_item` | — | non-destructive, idempotent | yes | **Catalog 1.12.0.** Changes the text or checks / unchecks a criterion; checking records who and when. |
| `update_cycle` | write | Implemented | `cycle`, `description`, `end_date`, `name`, `project`, `start_date` | — | non-destructive, idempotent | no |  |
| `update_label` | write | Partial | `color`, `group`, `label`, `name`, `parent`, `project` | `group`, `parent` | non-destructive, idempotent | no | `group` and `parent` are refused. |
| `update_module` | write | Partial | `description`, `lead`, `module`, `name`, `project`, `start_date`, `status`, `target_date` | `lead`, `start_date`, `target_date` | non-destructive, idempotent | no | `lead`, `start_date`, `target_date` are refused. |
| `update_project` | write | Partial | `confirm`, `description`, `icon`, `lead`, `name`, `project`, `visibility` | `lead` | destructive, idempotent | no | Changing `visibility` needs `confirm: true` and a person's approval. `lead` is refused. |
| `update_state` | write | Implemented | `color`, `default`, `group`, `name`, `project`, `state` | — | non-destructive, idempotent | no |  |
| `update_work_item` | write | Implemented | `add_labels`, `archived`, `assignees`, `cycle`, `description`, `due_date`, `estimate`, `labels`, `modules`, `parent`, `priority`, `remove_labels`, `start_date`, `state`, `title`, `work_item` | — | non-destructive, idempotent | yes | **Catalog 1.10.0.** Accepts an identifier or a UUID; returns the enriched work item. `labels` replaces the list; `add_labels` and `remove_labels` change it and keep the other labels (giving `labels` with either is refused). `cycle` (a name or id; `none`, `""` or `null` clears), `modules` (replaces), `assignees` (replaces) and `estimate` as for create. `archived` true archives, false restores. All values are checked first; the item's own fields are written first, then labels, cycle, modules, and archive or restore last. |
| `update_work_items` | write | Implemented | `project`, `updates` | — | non-destructive, idempotent | yes | Each item is validated against `update_work_item`; ids are accepted. |
| `whoami` | read | Implemented | — | — | read-only | yes | Now reports the server build and contract version. |

## Value-level limits (not whole arguments)

| Tool | Argument | Refused value |
|---|---|---|
| `search` | `mode` | `semantic`, `hybrid` (only `keyword`) |
| `list_updates` | `tab` | `for_me`, `popular` (only `recent`) |
| `query_insight` | `unit` | `points` (only `items`) |
| `query_insight` | `view`, `filter` | any (listed above) |

These are enums in the schema, so a value outside the list is refused by the schema check, and the value that is
in the list but not built yet is refused by the handler with the same error shape.

## Pagination and ordering of `list_work_items`

* Offset pagination, as in the v1 contract (`limit` 1 to 200, default 50; `offset` 0 or more).
* One window over **all** the projects the caller can see, or over the one named. The order is total and does not
  depend on when the call is made: **project name, project id, then newest sequence first**. For a single project
  this is the order the tool always had; for several projects it is the order the old per-project loop produced
  when everything fitted in one page.
* The answer carries `total` (matches before the window), `limit`, `offset`, `has_more` and `next_offset`.
  `next_offset` is `offset + items returned`, or `null` on the last page. With `items` (an explicit list) there is
  no paging; `missing` names the references that matched nothing visible.
* Offsets are positions, so a work item created or moved while someone walks the pages can shift them. Cursor
  paging, which the REST API already has, is not available here yet.

## How it is kept true

| Check | Where |
|---|---|
| Every advertised argument of every implemented tool is either carried out or refused by name, and exactly the ones marked "Not available yet" in the catalog are refused (a call is made for each of the ~220 arguments) | `TestMCPEveryAdvertisedArgumentIsHonouredOrRefused` |
| The deferred table in `contract.go` and the catalog's "Not available yet" marks are the same list, batch tools included | `TestDeferredArgumentsAreMarkedInTheCatalog` |
| Every catalog schema compiles in the validator (an unknown keyword is an error, never skipped) | `TestEveryCatalogSchemaCompilesAndIsAnObject` |
| Every tool has its annotations decided, read tools are read-only, deleting tools are destructive | `TestEveryToolHasItsAnnotationsDecided`, `TestMCPToolAnnotationsTellTheTruth`, `TestTheOfficialClientCanUseTheEndpoint` |
| Every tool result in every MCP test is checked against the tool's output schema; the schemas advertised are checked again with the SDK's own JSON schema library | `failOnOutputMismatch` in `tool()`, `TestMCPResultsMatchTheAdvertisedOutputSchemas` |
| The list of tools implemented and their schemas equal the catalog | `TestImplementedToolsMatchTheV1Catalog` |
| A matrix row exists for every catalog tool | `TestContractMatrixListsEveryTool` |

Tools without an output schema (35 of 46) still return the JSON of their service; their schemas are not written yet.
