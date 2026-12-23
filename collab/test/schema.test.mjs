import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import * as Y from 'yjs';
import { markdownToJSON, legacyToMarkdown, readMarkdown, writeMarkdown } from '../src/schema.mjs';

const roundTrip = (md) => {
	const d = new Y.Doc();
	writeMarkdown(d, md);
	return readMarkdown(d);
};

describe('the page schema', () => {
	const pages = {
		headings: '# One\n\n## Two\n\n### Three',
		marks: 'Some **bold**, *italic*, ~~gone~~, <u>under</u>, `code` and [a link](https://example.com/a).',
		lists: '- a\n- b\n\n1. one\n2. two\n\n- [ ] todo\n- [x] done',
		quote: '> quoted\n> lines',
		table: '| a   | b   |\n| --- | --- |\n| 1   | 2   |',
		code: '```js\nlet a = 1;\n\nlet b = 2;\n```',
		image: '![shot](/favicon.svg)',
		rule: 'above\n\n---\n\nbelow'
	};
	for (const [name, md] of Object.entries(pages)) {
		it(`keeps ${name} through nodes and back`, () => assert.equal(roundTrip(md), md));
	}

	it('keeps callouts as editable blocks, including empty ones', () => {
		const text = ':::callout\n\nA **note**\n\n- One\n- Two\n\n:::';
		assert.equal(markdownToJSON(text).content[0].type, 'callout');
		assert.equal(roundTrip(text), text);
		assert.equal(markdownToJSON(':::callout\n:::').content[0].content[0].type, 'paragraph');
		const withCode = ':::callout\n\n```\n:::\n```\n\n:::';
		assert.equal(roundTrip(withCode), withCode);
	});

	it('keeps inline and block equations in Markdown', () => {
		const text = 'For $x^2$, use:\n\n$$\n\\frac{a}{b}\n$$';
		const nodes = markdownToJSON(text).content;
		assert.equal(nodes[0].content[1].type, 'inlineMath');
		assert.equal(nodes[1].type, 'blockMath');
		assert.equal(roundTrip(text), text);
		assert.equal(markdownToJSON('It costs $5 or $10.').content[0].content.length, 1);
		const escaped = 'An escaped \\$x$ stays plain.';
		assert.equal(roundTrip(escaped), escaped);
	});

	it('reading a document never changes it', () => {
		const d = new Y.Doc();
		writeMarkdown(d, 'x');
		d.getXmlFragment('default').toArray()[0].insert(0, [new Y.XmlText('split ')]); // two texts side by side, which the reader would join
		let updates = 0;
		d.on('update', () => updates++);
		readMarkdown(d);
		assert.equal(updates, 0);
	});

	it('puts a blank line where the old editor showed a break', () => {
		assert.equal(legacyToMarkdown('a\nb'), 'a\n\nb');
		assert.equal(legacyToMarkdown('- a\n- b'), '- a\n- b');
		assert.equal(legacyToMarkdown('- a\n| x |\n| - |'), '- a\n\n| x |\n| - |');
		assert.equal(legacyToMarkdown('```\na\nb\n```\ntext'), '```\na\nb\n```\n\ntext');
		assert.equal(legacyToMarkdown('# t\ntext'), '# t\n\ntext');
		assert.equal(legacyToMarkdown('a\n\nb'), 'a\n\nb');
	});

	// What the old editor held was plain text of Markdown lines; after the conversion the same text must be read from the nodes.
	const converted = (text) => roundTrip(legacyToMarkdown(text));
	it('keeps the characters of ordinary writing as they were typed', () => {
		const text = 'Workspace > Project & co, snake_case_name, x < y, 3 * 4, see https://example.com/a_b and `a_b`';
		assert.equal(converted(text), 'Workspace > Project & co, snake_case_name, x < y, 3 \\* 4, see https://example.com/a_b and `a_b`');
	});
	it('keeps every block of code of a list item, taken out of the list', () => {
		const text = '3. Build:\n\n   ```bash\n   one\n   ```\n\n   ```bash\n   two\n   ```\n\n4. Next';
		const out = converted(text);
		assert.ok(out.includes('```bash\none\n```') && out.includes('```bash\ntwo\n```'), out);
	});
	it('reads a table that followed a list or a line of text without a blank line', () => {
		const out = converted('Intro\n- a\n- b\n| x | y |\n| - | - |\n| 1 | 2 |\nafter');
		assert.ok(/\| x +\| y +\|/.test(out) && out.includes('Intro\n\n- a\n- b') && out.endsWith('after'), out);
	});
	it('keeps a line of its own for each line of plain text', () => {
		assert.equal(converted('one\ntwo\nthree'), 'one\n\ntwo\n\nthree');
	});
});
