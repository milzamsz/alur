// @ts-nocheck -- runs under node:test, and this project carries no node typings
//
// The acceptance-criteria / decision writing convention in
// docs/work-items-acceptance-and-decisions.md, proved against the editor
// schema. The two strings below are byte-identical to the fenced blocks in
// that document, and (in internal/server/work_item_convention_test.go) to
// what REST and MCP store and return.
import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { markdownToJSON, jsonToMarkdown, legacyToMarkdown } from './schema.mjs';

const rt = (src) => jsonToMarkdown(markdownToJSON(src));
// The document editor opens a description as markdownToJSON(legacyToMarkdown(text))
// and saves jsonToMarkdown(editor.getJSON()): a stored description's path
// through a human edit in the web editor.
const crossRt = (src) => rt(legacyToMarkdown(src));

const TEMPLATE = `## Acceptance criteria

- [ ] First observable criterion
  - Evidence: where the proof will be recorded
- [x] Second observable criterion, already verified
  - Evidence: link or note recorded when it was checked

## Decision

Status: Proposed

Owner: Human owner name or role

Rationale: Why this decision, and what was rejected

Supersedes: none`;

const EXAMPLE = `## Acceptance criteria

- [ ] Beta terms are published
  - Evidence: Beta Playbook linked from this item
- [ ] No more than ten workspaces are admitted to the beta
- [x] Four launch children exist (terms, landing page, announcement, onboarding), and terms and landing page block the announcement
  - Evidence: relations recorded on APP-2

## Decision

Status: Proposed

Owner: Ada

Rationale: A small beta gives feedback we can act on. The terms are recorded in [Beta Playbook](/app/acme/wiki/beta-playbook). The limit of ten workspaces is still a proposal, so this stays Proposed until the human owner approves it.

Supersedes: none`;

function collect(node, type, out = []) {
	if (!node || typeof node !== 'object') return out;
	if (node.type === type) out.push(node);
	for (const child of node.content ?? []) collect(child, type, out);
	for (const child of node.marks ?? []) collect(child, type, out);
	return out;
}

describe('Writing convention: template and worked example survive the editor', () => {
	it('round-trips the template byte for byte, direct and cross-entry', () => {
		assert.equal(rt(TEMPLATE), TEMPLATE);
		assert.equal(crossRt(TEMPLATE), TEMPLATE);
	});

	it('round-trips the worked synthetic example byte for byte, direct and cross-entry', () => {
		assert.equal(rt(EXAMPLE), EXAMPLE);
		assert.equal(crossRt(EXAMPLE), EXAMPLE);
	});

	it('keeps both headings at level 2 and the checked states, evidence lines included', () => {
		for (const src of [TEMPLATE, EXAMPLE]) {
			const doc = markdownToJSON(src);
			assert.deepEqual(
				collect(doc, 'heading').map((h) => h.attrs.level),
				[2, 2]
			);
			assert.deepEqual(
				collect(doc, 'taskItem').map((t) => t.attrs.checked),
				src === TEMPLATE ? [false, true] : [false, false, true]
			);
		}
		assert.ok(crossRt(TEMPLATE).includes('  - Evidence: where the proof will be recorded'));
		assert.ok(crossRt(EXAMPLE).includes('[Beta Playbook](/app/acme/wiki/beta-playbook)'));
	});

	it('a toggled checkbox changes only that line, on both editor paths', () => {
		const toggled = TEMPLATE.replace('- [ ] First observable criterion', '- [x] First observable criterion');
		assert.notEqual(toggled, TEMPLATE);
		const before = TEMPLATE.split('\n');
		const after = toggled.split('\n');
		assert.equal(after.length, before.length);
		assert.deepEqual(
			before.filter((line, i) => line !== after[i]),
			['- [ ] First observable criterion']
		);
		assert.equal(rt(toggled), toggled);
		assert.equal(crossRt(toggled), toggled);
	});

	it('consecutive Decision fields gain blank lines only on the editor-open path', () => {
		const consecutive = `## Decision

Status: Proposed
Owner: Human owner name or role
Rationale: Why this decision, and what was rejected
Supersedes: none`;
		const paragraphs = `## Decision

Status: Proposed

Owner: Human owner name or role

Rationale: Why this decision, and what was rejected

Supersedes: none`;
		// Direct editor-schema parse keeps the soft breaks in one paragraph...
		assert.equal(rt(consecutive), consecutive);
		// ...but editor-open inserts blank lines, landing on the paragraph form.
		assert.equal(crossRt(consecutive), paragraphs);
		assert.equal(rt(paragraphs), paragraphs);
		assert.equal(crossRt(paragraphs), paragraphs);
	});
});
