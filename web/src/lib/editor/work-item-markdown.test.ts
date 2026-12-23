// @ts-nocheck -- runs under node:test, and this project carries no node typings
//
// Characterization: what the current code actually does with a work-item
// description. No behavior is prescribed here; every expectation is the observed
// behavior of markdownToJSON/jsonToMarkdown (the editor schema), legacyToMarkdown
// (the old plain-text shim the document editor applies before parsing) and the
// safe preview renderer in ../markdown.ts. Gaps found are pinned as-is and
// recorded in docs/work-items-markdown-contract.md.
import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { markdownToJSON, jsonToMarkdown, legacyToMarkdown } from './schema.mjs';
import { render } from '../markdown.ts';

const rt = (src) => jsonToMarkdown(markdownToJSON(src));
// The document editor opens a description as markdownToJSON(legacyToMarkdown(text))
// and saves jsonToMarkdown(editor.getJSON()), so this is the cross-entry path a
// REST/MCP-written description takes through the editor.
const crossRt = (src) => rt(legacyToMarkdown(src));

function collect(node, type, out = []) {
	if (!node || typeof node !== 'object') return out;
	if (node.type === type) out.push(node);
	for (const child of node.content ?? []) collect(child, type, out);
	for (const child of node.marks ?? []) collect(child, type, out);
	return out;
}
const links = (src) => collect(markdownToJSON(src), 'link').map((l) => l.attrs);
const texts = (src) => collect(markdownToJSON(src), 'text').map((t) => t.text);

describe('editor schema round-trip (markdownToJSON -> jsonToMarkdown)', () => {
	it('reads "# heading?" and headings as headings, not literal text', () => {
		assert.equal(rt('# heading?'), '# heading?');
		const h = collect(markdownToJSON('# heading?'), 'heading');
		assert.equal(h.length, 1);
		assert.equal(h[0].attrs.level, 1);
		assert.deepEqual(texts('# heading?'), ['heading?']);
		assert.equal(rt('#nospace'), '#nospace');
		assert.equal(collect(markdownToJSON('#nospace'), 'heading').length, 0);
		assert.equal(rt('# H1\n\n## H2\n\n###### H6'), '# H1\n\n## H2\n\n###### H6');
		assert.deepEqual(
			collect(markdownToJSON('# H1\n\n## H2\n\n###### H6'), 'heading').map((x) => x.attrs.level),
			[1, 2, 6]
		);
	});

	it('preserves Unicode, emoji and combining marks byte for byte', () => {
		for (const s of ['Pajak — rekonsiliasi', 'Emoji \u{1F600} combining é 日本語']) {
			assert.equal(rt(s), s);
			assert.equal(crossRt(s), s);
		}
	});

	it('normalizes _italic_ to *italic*; bold, code and strike survive', () => {
		assert.equal(
			rt('A **bold** and *italic* and `code` and _under_.'),
			'A **bold** and *italic* and `code` and *under*.'
		);
		assert.equal(rt('~~gone~~'), '~~gone~~');
		assert.equal(rt('---\n\n~~gone~~'), '---\n\n~~gone~~');
	});

	it('preserves nested bullet and ordered lists', () => {
		assert.equal(rt('- one\n  - nested\n  - nested2\n- two'), '- one\n  - nested\n  - nested2\n- two');
		assert.equal(rt('1. first\n2. second\n   1. sub'), '1. first\n2. second\n   1. sub');
		assert.equal(rt('* one\n* two'), '- one\n- two');
		assert.equal(rt('1) first\n2) second'), '1. first\n2. second');
	});

	it('preserves checklists with their checked state', () => {
		const src = '- [ ] open\n- [x] done';
		assert.equal(rt(src), src);
		assert.deepEqual(
			collect(markdownToJSON(src), 'taskItem').map((t) => t.attrs.checked),
			[false, true]
		);
	});

	it('re-serializes GFM tables padded, with a leading and trailing newline', () => {
		assert.equal(
			rt('| a | b |\n| --- | --- |\n| 1 | 2 |'),
			'\n| a   | b   |\n| --- | --- |\n| 1   | 2   |\n'
		);
		const aligned = rt('| a | b |\n| :--- | ---: |\n| 1 | 2 |');
		assert.equal(aligned, '\n| a   | b   |\n| :--- | ---: |\n| 1   | 2   |\n');
		assert.deepEqual(
			collect(markdownToJSON('| a | b |\n| :--- | ---: |\n| 1 | 2 |'), 'tableHeader').map((c) => c.attrs.align),
			['left', 'right']
		);
	});

	it('preserves fenced code, blockquotes and hard breaks', () => {
		const fence = String.fromCharCode(96).repeat(3);
		const fenced = fence + 'js\nconst x = "\u003cb\u003e**y**\u003c/b\u003e";\n' + fence;
		assert.equal(rt(fenced), fenced);
		assert.equal(rt('> quoted **text**\n> second line'), '> quoted **text**\n> second line');
		assert.equal(rt('line  \nnext  '), 'line  \nnext  ');
	});

	it('keeps every link href verbatim in the schema, including unsafe ones', () => {
		assert.equal(rt('[site](https://example.com/x)'), '[site](https://example.com/x)');
		assert.equal(rt('[mail](mailto:a@example.com)'), '[mail](mailto:a@example.com)');
		assert.equal(rt('[rel](/app/acme/wiki) and [bare](page-2)'), '[rel](/app/acme/wiki) and [bare](page-2)');
		assert.equal(rt('[x](javascript:alert(1))'), '[x](javascript:alert(1))');
		assert.equal(rt('[x](data:text/html;base64,PHNjcmlwdD4=)'), '[x](data:text/html;base64,PHNjcmlwdD4=)');
		assert.equal(rt('[a](https://example.com "T")'), '[a](https://example.com "T")');
		assert.deepEqual(links('[m](mailto:a@example.com)'), [{ href: 'mailto:a@example.com', title: null }]);
		assert.deepEqual(links('[x](javascript:alert(1))'), [{ href: 'javascript:alert(1)', title: null }]);
		assert.equal(rt('https://example.com/x'), 'https://example.com/x');
		assert.equal(rt('a@example.com'), '[a@example.com](mailto:a@example.com)');
	});

	it('keeps image references verbatim, whatever the source', () => {
		const src = '![pic](/api/v2/file) and ![ext](https://evil.example/x.png)';
		assert.equal(rt(src), src);
		assert.equal(rt('![x](javascript:alert(1))'), '![x](javascript:alert(1))');
		assert.deepEqual(
			collect(markdownToJSON(src), 'image').map((i) => i.attrs.src),
			['/api/v2/file', 'https://evil.example/x.png']
		);
	});

	it('treats script and inline HTML as text, escaping the tag brackets', () => {
		const script = '\u003cscript\u003ealert(1)\u003c/script\u003e';
		assert.equal(rt(script), '&lt;script>alert(1)&lt;/script>');
		assert.deepEqual(texts(script), [script]);
		assert.equal(
			rt('Text with \u003cb\u003ebold-html\u003c/b\u003e and \u003cimg src=x onerror=alert(1)\u003e end'),
			'Text with &lt;b>bold-html&lt;/b> and &lt;img src=x onerror=alert(1)> end'
		);
		assert.equal(rt('\u003cu onclick=alert(1)\u003ex\u003c/u\u003e'), '&lt;u onclick=alert(1)>x&lt;/u>');
	});

	it('has no footnote or raw-HTML-block node: text survives, markup is escaped', () => {
		assert.equal(
			rt('Text[^1] here.\n\n[^1]: The note.'),
			'Text\\[^1\\] here.\n\n\\[^1\\]: The note.'
		);
		assert.equal(
			rt('\u003cdiv class="x"\u003e\nRaw block\n\u003c/div\u003e'),
			'&lt;div class="x">\nRaw block\n&lt;/div>'
		);
		assert.equal(
			rt('\u003cdetails\u003e\n\u003csummary\u003eMore\u003c/summary\u003e\n\nhidden\n\n\u003c/details\u003e'),
			'&lt;details>\n&lt;summary>More&lt;/summary>\n\nhidden\n\n&lt;/details>'
		);
	});

	it('collapses empty and whitespace-only input to an empty document', () => {
		assert.equal(rt(''), '');
		assert.equal(rt('  \n\t \n '), '');
		assert.deepEqual(markdownToJSON('  \n\t \n ').content ?? [], []);
	});

	it('normalizes CRLF to LF; a soft line break stays in one paragraph', () => {
		assert.equal(rt('one\r\ntwo\r\n\r\nthree'), 'one\ntwo\n\nthree');
		assert.equal(rt('alpha\nbeta'), 'alpha\nbeta');
	});
});

describe('legacy plain text through legacyToMarkdown', () => {
	it('leaves "# heading?" a heading: legacy text gets no literal exemption', () => {
		assert.equal(legacyToMarkdown('# heading?'), '# heading?');
		assert.equal(crossRt('# heading?'), '# heading?');
		assert.equal(collect(markdownToJSON(legacyToMarkdown('# heading?')), 'heading').length, 1);
	});

	it('keeps Unicode and emoji, but puts a blank line between plain lines', () => {
		const src = 'Pajak — rekonsiliasi\nbaris kedua \u{1F600}';
		assert.equal(legacyToMarkdown(src), 'Pajak — rekonsiliasi\n\nbaris kedua \u{1F600}');
		assert.equal(crossRt(src), 'Pajak — rekonsiliasi\n\nbaris kedua \u{1F600}');
		assert.equal(legacyToMarkdown('alpha\nbeta'), 'alpha\n\nbeta');
		assert.equal(crossRt('alpha\nbeta'), 'alpha\n\nbeta');
	});

	it('puts the blank line a following table needs, then the table is padded', () => {
		const src = 'intro\n| a | b |\n| --- | --- |\n| 1 | 2 |';
		assert.equal(legacyToMarkdown(src), 'intro\n\n| a | b |\n| --- | --- |\n| 1 | 2 |');
		assert.equal(crossRt(src), 'intro\n\n\n| a   | b   |\n| --- | --- |\n| 1   | 2   |\n');
	});

	it('keeps whitespace-only text, which the editor parse then drops', () => {
		assert.equal(legacyToMarkdown('  \n\t \n '), '  \n\t \n ');
		assert.equal(crossRt('  \n\t \n '), '');
	});

	it('keeps CRLF in the text; the editor parse splits every line there too', () => {
		assert.equal(legacyToMarkdown('one\r\ntwo\r\n\r\nthree'), 'one\r\n\ntwo\r\n\r\nthree');
		assert.equal(crossRt('one\r\ntwo\r\n\r\nthree'), 'one\n\ntwo\n\nthree');
	});

	it('turns a trailing-space line break into a paragraph break', () => {
		assert.equal(legacyToMarkdown('line  \nnext  '), 'line  \n\nnext  ');
		assert.equal(crossRt('line  \nnext  '), 'line  \n\nnext  ');
	});
});

describe('cross-entry: a stored description opened and saved by the editor', () => {
	it('round-trips the supported subset unchanged', () => {
		for (const s of [
			'# H1\n\n## H2\n\n###### H6',
			'Pajak — rekonsiliasi',
			'- one\n  - nested\n  - nested2\n- two',
			'1. first\n2. second\n   1. sub',
			'- [ ] open\n- [x] done',
			'[site](https://example.com/x)',
			'> quoted **text**\n> second line',
			'---\n\n~~gone~~'
		]) {
			assert.equal(crossRt(s), s, s);
		}
	});

	it('normalizes rather than loses: tables, _italic_, autolinked mail', () => {
		assert.equal(crossRt('| a | b |\n| --- | --- |\n| 1 | 2 |'), '\n| a   | b   |\n| --- | --- |\n| 1   | 2   |\n');
		assert.equal(crossRt('Words with _under_ emphasis.'), 'Words with *under* emphasis.');
		assert.equal(crossRt('a@example.com'), '[a@example.com](mailto:a@example.com)');
	});

	it('keeps unsafe hrefs and escaped HTML as inert text on the way back', () => {
		assert.equal(crossRt('[x](javascript:alert(1))'), '[x](javascript:alert(1))');
		assert.equal(crossRt('\u003cscript\u003ealert(1)\u003c/script\u003e'), '&lt;script>alert(1)&lt;/script>');
		assert.equal(
			crossRt('\u003cdiv class="x"\u003e\nRaw block\n\u003c/div\u003e'),
			'&lt;div class="x">\n\nRaw block\n\n&lt;/div>'
		);
	});

	it('loses whitespace-only content and footnote form, keeping the words', () => {
		assert.equal(crossRt('  \n\t \n '), '');
		assert.equal(crossRt('Text[^1] here.\n\n[^1]: The note.'), 'Text\\[^1\\] here.\n\n\\[^1\\]: The note.');
	});
});

describe('safe preview renderer (render in ../markdown.ts)', () => {
	it('renders "# heading?" as an h1 and "#nospace" as a paragraph', () => {
		assert.match(render('# heading?'), /\x3ch1 id="h-heading"/);
		assert.equal(render('#nospace'), '\u003cp class="my-2 leading-7">#nospace\u003c/p\u003e');
	});

	it('keeps Unicode; _italic_ stays literal here, unlike in the editor', () => {
		assert.equal(render('Pajak — rekonsiliasi'), '\u003cp class="my-2 leading-7">Pajak — rekonsiliasi\u003c/p\u003e');
		assert.equal(
			render('A **bold** and *italic* and `code` and _under_.'),
			'\u003cp class="my-2 leading-7">A \u003cstrong>bold\u003c/strong> and \u003cem>italic\u003c/em> and \u003ccode class="rounded bg-muted px-1 py-0.5 font-mono text-[0.9em]">code\u003c/code> and _under_.\u003c/p\u003e'
		);
		assert.match(render('~~gone~~'), /\x3cdel>gone\x3c\/del>/);
	});

	it('flattens nested lists to one level', () => {
		assert.equal(
			render('- one\n  - nested\n  - nested2\n- two'),
			'\u003cul class="my-2 list-disc pl-6">\u003cli>one\u003c/li>\u003cli>nested\u003c/li>\u003cli>nested2\u003c/li>\u003cli>two\u003c/li>\u003c/ul>'
		);
		assert.match(render('1. first\n2. second\n   1. sub'), /\x3cli>first\x3c\/li>\x3cli>second\x3c\/li>\x3cli>sub\x3c\/li>/);
	});

	it('renders checklists as disabled checkboxes, done checked', () => {
		const out = render('- [ ] open\n- [x] done');
		assert.match(out, /\x3cinput type="checkbox" disabled\s+class=/);
		assert.match(out, /\x3cinput type="checkbox" disabled checked class=/);
	});

	it('renders tables with inline marks, ignoring column alignment', () => {
		assert.equal(
			render('| a | b |\n| --- | --- |\n| 1 | **2** |'),
			'\u003cdiv class="my-2 overflow-x-auto">\u003ctable class="w-full border-collapse text-sm">\u003cthead>\u003ctr>\u003cth class="border px-2 py-1 text-left font-medium">a\u003c/th>\u003cth class="border px-2 py-1 text-left font-medium">b\u003c/th>\u003c/tr>\u003c/thead>\u003ctbody>\u003ctr>\u003ctd class="border px-2 py-1">1\u003c/td>\u003ctd class="border px-2 py-1">\u003cstrong>2\u003c/strong>\u003c/td>\u003c/tr>\u003c/tbody>\u003c/table>\u003c/div>'
		);
		assert.doesNotMatch(render('| a | b |\n| :--- | ---: |\n| 1 | 2 |'), /right/);
	});

	it('escapes fenced code without reading marks inside it', () => {
		const fence = String.fromCharCode(96).repeat(3);
		assert.equal(
			render(fence + 'js\nconst x = "\u003cb\u003e**y**\u003c/b\u003e";\n' + fence),
			'\u003cpre class="overflow-x-auto rounded-md bg-muted p-3 font-mono text-xs" data-lang="js">\u003ccode>const x = &quot;&lt;b&gt;**y**&lt;/b&gt;&quot;;\u003c/code>\u003c/pre>'
		);
	});

	it('renders blockquotes and rules', () => {
		assert.match(render('> quoted **text**\n> second line'), /\x3cblockquote[^>]*>[^]*quoted \x3cstrong>text\x3c\/strong>/);
		assert.match(render('---'), /\x3chr/);
	});

	it('links only https and root-relative targets; mailto, bare and unsafe stay literal', () => {
		assert.match(
			render('[site](https://example.com/x)'),
			/\x3ca href="https:\/\/example\.com\/x" target="_blank" rel="noopener noreferrer"/
		);
		assert.match(render('[rel](/app/acme/wiki)'), /\x3ca href="\/app\/acme\/wiki" class=/);
		assert.equal(render('[mail](mailto:a@example.com)'), '\u003cp class="my-2 leading-7">[mail](mailto:a@example.com)\u003c/p\u003e');
		assert.equal(render('[bare](page-2)'), '\u003cp class="my-2 leading-7">[bare](page-2)\u003c/p\u003e');
		assert.equal(render('[t](tel:+123)'), '\u003cp class="my-2 leading-7">[t](tel:+123)\u003c/p\u003e');
		assert.equal(render('[x](javascript:alert(1))'), '\u003cp class="my-2 leading-7">[x](javascript:alert(1))\u003c/p\u003e');
		assert.equal(
			render('[x](data:text/html;base64,PHNjcmlwdD4=)'),
			'\u003cp class="my-2 leading-7">[x](data:text/html;base64,PHNjcmlwdD4=)\u003c/p\u003e'
		);
	});

	it('draws only root-relative images; external becomes a link, unsafe stays literal', () => {
		assert.match(render('![pic](/api/v2/file)'), /\x3cimg src="\/api\/v2\/file" alt="pic"/);
		const ext = render('![ext](https://evil.example/x.png)');
		assert.doesNotMatch(ext, /\x3cimg/);
		assert.match(ext, /\x3ca href="https:\/\/evil\.example\/x\.png"[^>]*>ext\x3c\/a>/);
		assert.equal(render('![x](javascript:alert(1))'), '\u003cp class="my-2 leading-7">![x](javascript:alert(1))\u003c/p\u003e');
		assert.doesNotMatch(render('![x](data:image/png;base64,AAA=)'), /\x3cimg|\x3ca /);
	});

	it('never emits executable markup for hostile fixtures', () => {
		const hostile = [
			'\u003cscript\u003ealert(1)\u003c/script\u003e',
			'\u003cimg src=x onerror=alert(1)\u003e',
			'\u003csvg onload=alert(1)\u003e',
			'\u003ciframe src=x\u003e\u003c/iframe\u003e',
			'\u003ca href="javascript:alert(1)"\u003ex\u003c/a\u003e',
			'# \u003cimg src=x onerror=1\u003e',
			'- \u003ciframe src=x\u003e',
			'> \u003csvg onload=1\u003e',
			'[x](javascript:alert(1))',
			'[x](data:text/html;base64,PHNjcmlwdD4=)'
		];
		for (const src of hostile) {
			const out = render(src);
			assert.doesNotMatch(out, /\x3c(script|svg|iframe)[\s>]/i, src);
			assert.doesNotMatch(out, /\x3c(img|a)\s[^>]*\son\w+\s*=/i, src);
			assert.doesNotMatch(out, /href="(javascript|data):/i, src);
		}
		const u = render('\u003cu onclick=alert(1)\u003ex\u003c/u\u003e');
		assert.equal(u.includes('\u003cu'), false);
	});

	it('whitelists only a bare attributes-free underline tag', () => {
		assert.equal(render('\u003cu\u003ex\u003c/u\u003e'), '\u003cp class="my-2 leading-7">\u003cu>x\u003c/u>\u003c/p\u003e');
	});

	it('shows footnotes and raw HTML blocks as literal escaped text', () => {
		assert.equal(
			render('Text[^1] here.\n\n[^1]: The note.'),
			'\u003cp class="my-2 leading-7">Text[^1] here.\u003c/p\u003e\n\u003cp class="my-2 leading-7">[^1]: The note.\u003c/p\u003e'
		);
		assert.equal(
			render('\u003cdiv class="x"\u003e\nRaw block\n\u003c/div\u003e'),
			'\u003cp class="my-2 leading-7">&lt;div class=&quot;x&quot;&gt;\u003cbr>Raw block\u003cbr>&lt;/div&gt;\u003c/p\u003e'
		);
	});

	it('renders a details block the editor schema does not support', () => {
		const out = render('\u003cdetails\u003e\n\u003csummary\u003eMore\u003c/summary\u003e\n\nhidden\n\n\u003c/details\u003e');
		assert.match(out, /\x3cdetails[^>]*>\x3csummary[^>]*>More\x3c\/summary>/);
		assert.match(out, /hidden/);
	});

	it('renders empty and whitespace-only as nothing, and normalizes CRLF', () => {
		assert.equal(render(''), '');
		assert.equal(render('  \n\t \n '), '');
		assert.equal(render('one\r\ntwo\r\n\r\nthree'), '\u003cp class="my-2 leading-7">one\u003cbr>two\u003c/p\u003e\n\u003cp class="my-2 leading-7">three\u003c/p\u003e');
	});
});