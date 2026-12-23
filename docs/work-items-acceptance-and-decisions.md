# Work items: acceptance criteria and decisions — the writing convention

A writing convention for two headed sections in a work-item description,
on trial. It works with what exists today: the Markdown description, the checklist node, and comments. There is no
new persistence behind it.

What this convention is not:

- Criteria are **text in the description, not durable rows**. There is no
  per-criterion identity, owner, history, or query.
- Criteria are **independent of the work item's Done state** (by design, not
  tested behaviour: no test asserts this negative). Checking a box does not
  move the item, and moving the item does not check any box. There is no
  Done gate.
- A `## Decision` section is **text, not a decision lifecycle**. Nothing in
  the system reads its fields, enforces its status values, or records who set
  them. The `Status:` line is a human/agent writing rule only (below).

Every behavioral claim in this document is tied to a named test: the two
convention suites added with it
(`web/src/lib/editor/work-item-convention.test.ts`,
`internal/server/work_item_convention_test.go`) or the suites named in
[the Markdown contract](work-items-markdown-contract.md), except statements
marked "by design, not tested", which are convention rules rather than
tested behaviour. Storage limits and renderer/editor divergences are defined
there and linked, not restated.

## Acceptance criteria convention

A heading `## Acceptance criteria`, followed by a task list. One observable
criterion per line: something a reader can verify as true or false, not an
activity ("write tests" is an activity; "the new test passes in CI" is a
criterion). Check a criterion by changing `- [ ]` to `- [x]` when its evidence
exists, and record that evidence on an indented line under it:

- an indented `- Evidence: ...` line under a criterion is part of that
  criterion's text (proved by both convention suites, which round-trip and
  store the template with its evidence lines unchanged).

Plainly, what this does not give:

- **No per-criterion owner.** Ownership stays with the work item's assignees;
  a criterion line cannot carry its own owner.
- **No order guarantee beyond text order.** Lines stay in the order written,
  but nothing assigns them stable positions; inserting a line shifts the
  rest, and no reader should refer to "criterion 3" across edits.
- **No history or query.** Editing a line overwrites it. There is no record
  of who checked a box or when, and no way to list unchecked criteria across
  items — a reader must open each description and read the text.
- **No tie to Done.** See above: independent in both directions.

## Decision convention

A heading `## Decision`, followed by these fields, one per paragraph:

| Field | Values / content |
| --- | --- |
| `Status:` | `Proposed`, `Approved`, or `Superseded` |
| `Owner:` | the human owner accountable for this decision |
| `Rationale:` | why, and what alternatives were rejected |
| `Supersedes:` | a work item identifier (e.g. `APP-2`), a Page link, or `none` |

Rules:

- **Only a human owner sets `Status: Approved`.** An agent may write or
  update a decision with `Status: Proposed` (and may record new rationale or
  a supersession proposal), but approval is the human owner's act — for
  example, they edit the line to `Approved` themselves. The system does not
  enforce this; it is the convention an agent follows.
- When a decision replaces an older one, set the old one's status to
  `Superseded` and the new one's `Supersedes:` to the old work item or Page.
  Do not silently rewrite the old rationale.
- Write the fields as separate paragraphs (blank line between each), exactly
  as in the template below. Consecutive field lines also round-trip through
  the editor schema directly, but opening the item in the web editor and
  saving inserts a blank line between them — the paragraph form is identical
  on every entry point (web convention suite: "consecutive Decision fields
  gain blank lines only on the editor-open path"; the paragraph form is the
  template the server convention suite stores byte for byte, and editor
  behaviour generally is characterised in the Markdown contract).

## Copy-paste template

The exact text below is the string both convention suites store and
round-trip. Paste it into a description and replace the placeholder wording:

```markdown
## Acceptance criteria

- [ ] First observable criterion
  - Evidence: where the proof will be recorded
- [x] Second observable criterion, already verified
  - Evidence: link or note recorded when it was checked

## Decision

Status: Proposed

Owner: Human owner name or role

Rationale: Why this decision, and what was rejected

Supersedes: none
```

## Worked example (synthetic)

A beta launch, filled in. Synthetic example text. The limit is still a proposal,
so the decision stays `Proposed`:

```markdown
## Acceptance criteria

- [ ] Beta terms are published
  - Evidence: Beta Playbook linked from this item
- [ ] No more than ten workspaces are admitted to the beta
- [x] Four launch children exist (terms, landing page, announcement, onboarding), and terms and landing page block the announcement
  - Evidence: relations recorded on APP-2

## Decision

Status: Proposed

Owner: Ada

Rationale: A small beta gives feedback we can act on. The terms are recorded in [Beta Playbook](/app/acme/wiki/beta-playbook). The limit of ten workspaces is still a proposal, so this stays Proposed until the human owner approves it.

Supersedes: none
```

## How a human edits it (web editor)

Open the work item, edit the description in the editor, and write the two
headings and the checklist as ordinary Markdown. Toggle a criterion by
changing `[ ]` to `[x]` in the text (by design, not tested: clicking the
rendered checkbox in the web editor makes that same text change; what the
convention suites prove is the toggled text). The editor
parses the stored description and re-serializes it on save; the template and
example above survive that open-and-save path byte for byte, including
heading levels, checked states, evidence lines, field paragraphs, and the
Playbook link (web convention suite, cross-entry cases; editor behaviour
generally in the Markdown contract).

## How an agent reads and writes it (REST and MCP)

The description is one Markdown string on the work item — there is no
criteria or decision API.

- **Read:** REST GET on the work item returns the description byte for byte;
  MCP `get_work_item` returns the same string (server convention suite,
  cross-checked against `TestWorkItemMarkdownStoredVerbatimAcrossEntryPoints`).
  Note MCP `list_work_items` never carries a description, so fetch the item
  singly to read its criteria or decision (Markdown contract).
- **Write:** set the full `description` via REST create/update or MCP
  `create_work_item` / `update_work_item`. To check one criterion, replace
  that one `- [ ]` line with `- [x]` (and add its evidence line) and write
  the whole description back; both convention suites prove a toggled write
  changes only that line. Omitting `description` on update leaves it
  unchanged, as before (`TestWorkItemMarkdownAbsentDescriptionUnchanged`).
- **Propose, don't approve:** an agent writes `Status: Proposed`; it never
  writes `Approved` on a human owner's behalf (convention rule above).

## Known limits

From [the Markdown contract](work-items-markdown-contract.md), which defines
them and names their tests — linked here, not restated:

- MCP writes trim leading/trailing whitespace; REST writes store verbatim.
  The template has no edge whitespace, so it is stored identically either
  way (server convention suite).
- The 1 MiB request-body cap bounds the description (envelope included);
  there is no description-specific limit (`TestWorkItemMarkdownLengthLimit`).
- The editor and the preview renderer are different renderers and diverge on
  some constructs, and one divergence touches this convention: the indented
  evidence lines are nested list items, and nested lists flatten in preview,
  so an evidence line shows there as a separate bullet after its criterion
  rather than nested under it (Markdown contract, "Nested bullet and ordered
  lists" row). What renders the same in both is headings, the top-level
  checklist items with their checked state, ordinary paragraphs such as the
  Decision fields, and root-relative links such as the example's Playbook
  link (Markdown contract tables; the web suite).
- One description string, edited whole: two people checking different boxes
  at the same time overwrite each other at line granularity. There is no
  per-criterion concurrency protection, because there are no criteria rows.

## When to revisit

This is a trial (D05). Revisit — and consider proposing independent criteria
rows — when usage shows:

- readers repeatedly need to find unchecked criteria across items, or
  per-criterion owner/history attribution;
- concurrent whole-description edits collide on checklist lines often enough
  to lose checked state;
- a team wants a Done gate over criteria (a separate decision, never a
  silent side effect of this convention).

No commitment is made here: independent rows, a decision lifecycle, or a
Done gate each need separate approval.

## Tests

- Web: `web/src/lib/editor/work-item-convention.test.ts` — the template and
  the worked example round-trip through `markdownToJSON`/`jsonToMarkdown`
  directly and through the editor-open path (`legacyToMarkdown` first), with
  heading levels and checked states intact; a toggled checkbox changes only
  its line; consecutive Decision field lines round-trip directly but gain
  blank lines on the editor-open path.
- Server: `internal/server/work_item_convention_test.go` — the template is
  stored byte for byte by REST create/update, returned equally by REST read
  and MCP `get_work_item`, stored identically via MCP create, and a toggled
  checkbox written back through REST and MCP update changes only that line;
  the worked example is stored and read back byte for byte.
