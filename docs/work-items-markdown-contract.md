# Work-item description: the Markdown contract as built

Characterization of the current behavior. Every statement below is backed by a
named test; gaps are recorded here, not fixed.

Entry points, and where each is proved:

| Path | What happens to the string | Proved by |
| --- | --- | --- |
| REST create/update (`internal/workitems/http.go`, `service.go`) | Stored verbatim, including edge whitespace, CRLF and empty string | `TestWorkItemMarkdownStoredVerbatimAcrossEntryPoints` |
| MCP create/update (`internal/mcp/tools.go`) | Stored after trimming leading/trailing whitespace (`args.str` applies `strings.TrimSpace` to every string argument) | same test |
| Web editor schema (`web/src/lib/editor/schema.mjs`) | Parsed to nodes and re-serialized; see the normalize/lose notes below | `web/src/lib/editor/work-item-markdown.test.ts` |
| Opening a stored description in the editor (`document-editor.svelte`: `markdownToJSON(legacyToMarkdown(text))`, saved with `jsonToMarkdown`) | The legacy shim runs first, so plain lines become separate paragraphs | cross-entry and legacy suites in the same web test |
| Preview renderer (`web/src/lib/markdown.ts` `render()`, via `MarkdownView`) | A second, different renderer from the editor; divergences below | renderer suite in the same web test |

Storage and reads, server side:

- The column is unbounded `text`; the service applies no description-specific
  length check and no trimming. Title is trimmed and capped, description is not.
- REST reads return the stored string byte for byte on single get and on list.
- MCP `get_work_item`, and the create/update responses, return it as stored.
- MCP `list_work_items` always omits `description` (general and explicit-items
  lists alike). Use `get_work_item` for one item's description.
- Update semantics: omitting `description` leaves it unchanged on both entry
  points; an explicit empty string clears it. Creating without a description
  stores `""`. (`TestWorkItemMarkdownAbsentDescriptionUnchanged`)
- The one server-side normalization is MCP-only: whitespace at both ends of a
  write is stripped, so a whitespace-only description written via MCP is
  stored as `""`, while REST stores it exactly. Interior whitespace, CRLF and
  Unicode are untouched by both.

## Supported subset, normalizations and fallbacks

Editor = `markdownToJSON` then `jsonToMarkdown`. Render = `render()` output.
"Cross-entry" = editor-open path (`legacyToMarkdown` first).

| Construct | Editor round-trip | Preview render |
| --- | --- | --- |
| `# heading?` | Heading level 1 with text `heading?`. There is no literal-text exemption: bare `# heading?` is a heading in editor and preview alike | `h1` (`#nospace` without a space stays a paragraph) |
| Headings `#`..`######` | Preserved with levels | `h1`..`h6` |
| Unicode, emoji, combining marks (`Pajak — rekonsiliasi`, emoji, `e` + combining acute, CJK) | Byte-for-byte preserved, direct and cross-entry (legacy shim only inserts blank lines between lines) | Preserved |
| `**bold**`, `*italic*`, inline code, `~~strike~~`, rules | Preserved; `_italic_` is normalized to `*italic*` | Bold/code/strike render; `_italic_` stays literal text (only `*...*` is recognized) |
| Nested bullet and ordered lists | Nesting preserved; `*` bullets become `-`, `1)` numbering becomes `1.` | Flattened to one level |
| Checklists `- [ ]` / `- [x]` | Preserved with checked state | Disabled checkboxes, done struck through |
| GFM tables | Same table, re-serialized padded with a leading and trailing newline; column alignment kept in the Markdown | Table rendered; alignment is not applied |
| Fenced code | Preserved including language tag; contents untouched | Escaped `pre` block; marks inside are not read |
| Blockquote | Preserved | Rendered blockquote |
| Links | Every href kept verbatim in the document and re-serialized, including `mailto:`, bare relative, `tel:`, `javascript:` and `data:`; link titles kept. A bare URL serializes back bare; a bare mail address becomes `[address](mailto:address)` | Only `http(s)://` and root-relative `/...` become anchors (external ones open in a new tab with `rel="noopener noreferrer"`). `mailto:`, bare relative, `tel:`, `javascript:` and `data:` targets render as the literal Markdown text — no anchor is emitted |
| Images | `src`/`alt` kept verbatim for any target, including unsafe schemes | Root-relative becomes an image; an external `https` image becomes a plain anchor (never an image); unsafe schemes render as literal text |
| Script tags and inline HTML | Treated as text; the words survive and nothing becomes a node. On serialize, the opening bracket of a tag is escaped, so a script tag comes back as visible escaped text | Fully escaped text. No script, event-handler attribute, iframe or svg tag is ever emitted; unsafe link/image targets never become attributes |
| Attribute-free underline tags | Escaped text like other HTML | The one inline-HTML exception: a bare underline tag with no attributes is emitted as a real underline element. With attributes (e.g. an event handler) it is escaped |
| Raw HTML blocks and details blocks | No such nodes: escaped text (cross-entry, the legacy shim also inserts blank lines between those lines) | Raw blocks are escaped paragraphs, except a details/summary block, which the preview renderer does render as a real collapsible block — a construct the editor cannot represent |
| Footnotes (`[^1]`) | Unsupported: brackets are escaped on serialize (`\[^1\]`), the note text survives as ordinary paragraphs | Literal text paragraphs |
| Empty string | Empty document, serializes to `""` | Renders nothing |
| Whitespace-only | Collapses to an empty document, serializes to `""` (cross-entry loses it at schema level) | Renders nothing. REST stores it verbatim; MCP stores `""` (trim) |
| CRLF line endings | Normalized to LF; soft breaks stay in one paragraph | Normalized to LF |
| Plain multi-line text | Direct parse keeps soft line breaks in one paragraph. Cross-entry (legacy shim) inserts a blank line between plain lines, so each line becomes its own paragraph; a trailing-space hard break likewise becomes a paragraph break | Lines join with a line break in one paragraph |
| Table with no blank line before it | Direct parse still recognizes the table (padding as above). Cross-entry inserts the blank line the legacy editor needed | Renders a table when the separator row is present |

Anything the editor does not understand falls back to text, never to an error
and never to dropped words — except whitespace-only content, which an editor
round-trip collapses to `""`. Anything the preview renderer does not
understand likewise falls back to literal or escaped text.

## Length limit

There is no description-specific limit in the service or the schema. The only
ceiling is the 1,048,576-byte (1 MiB) request-body cap both entry points
enforce before the description is reached: REST in `httpx.Decode`, MCP at its
HTTP boundary. The JSON envelope counts toward the cap, so the largest
accepted description depends on the entry point and call shape (for example,
REST create with title `T`: 1,048,546 bytes of description; an MCP call's
envelope is larger and varies with the tool and arguments). A body of exactly
1 MiB is accepted and stored in full.

Refusal shapes, one byte past the cap (`TestWorkItemMarkdownLengthLimit`):

- REST create and update: HTTP 422, `error.code` = `validation_failed`,
  `error.fields.body` = `http: request body too large`.
- MCP create and update: HTTP 413 with plain-text body
  `request body exceeds 1048576 bytes` (not a JSON-RPC error envelope — the
  cap fires before the tool runs).
- A refused update changes nothing: the previously stored description is
  still served afterwards on both entry points.

## Known gaps

1. No literal/Markdown discriminator. The server stores one string with no
   format marker, and every consumer interprets it as Markdown: a stored
   `# heading?` is a heading in the editor and in preview, and legacy plain
   text gets no literal exemption either. True literal support would need an
   explicit opt-in with provenance (per D01), which does not exist.
2. The editor schema does not sanitize link or image targets: `javascript:`
   and `data:` hrefs and sources survive into the document JSON and back into
   serialized Markdown (they are inert text there, and the preview renderer
   never emits them). These unit tests prove the preview renderer's output
   only; how the browser editor component renders a stored link mark in the
   DOM is not covered here.
3. Preview and editor are different renderers and disagree: mailto and
   bare-relative links are links in the editor but literal text in preview;
   `_italic_` works only after the editor normalizes it; nested lists flatten
   in preview; table alignment is kept by the editor and dropped by preview;
   details blocks exist only in preview. A description can therefore look
   different in preview, in the editor, and to a Markdown reader elsewhere.
4. MCP writes trim edge whitespace; REST writes do not. The same payload is
   stored differently depending on entry point, and whitespace-only content
   survives REST but not MCP. An editor round-trip additionally collapses
   whitespace-only content to empty at the schema level.
5. The maximum description size is an artifact of JSON envelope overhead
   under a shared 1 MiB body cap, not a stated product limit, and it differs
   between REST/MCP and between create/update. Oversize failures also have
   two different shapes (422 JSON envelope vs 413 plain text).
6. The MCP tool schema describes the description parameter as "details as
   plain text, one paragraph per line", but the server and editor treat the
   stored string as Markdown in full. Clients following the schema text
   under-use or misjudge the format.
7. Footnotes and raw HTML blocks have no node types anywhere; they degrade
   to escaped or literal text rather than rendering or erroring.
8. MCP list responses never carry the description, so list-then-read clients
   must fetch each item singly to see content.

## Tests

- Web: `web/src/lib/editor/work-item-markdown.test.ts` (editor round-trip,
  legacy conversion, cross-entry, preview renderer incl. hostile fixtures).
- Server: `internal/server/work_item_markdown_test.go`
  (`TestWorkItemMarkdownStoredVerbatimAcrossEntryPoints`,
  `TestWorkItemMarkdownAbsentDescriptionUnchanged`,
  `TestWorkItemMarkdownLengthLimit`).
- Run from the worktree root with the disposable PostgreSQL env sourced:
  `(cd web && pnpm install --frozen-lockfile && pnpm check && pnpm test)` and
  `go build ./... && go test -count=1 ./internal/server -run 'Test(WorkItemMarkdown|MCP|WorkItem)'`),
  plus `git diff --check`.
