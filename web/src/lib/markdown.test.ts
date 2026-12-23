// @ts-nocheck -- runs under node:test, and this project carries no node typings
import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import { inline, render } from './markdown.ts';

describe('inline', () => {
	it('writes the marks', () => {
		assert.equal(inline('**b** *i* ~~s~~ `c`'), '<strong>b</strong> <em>i</em> <del>s</del> <code class="rounded bg-muted px-1 py-0.5 font-mono text-[0.9em]">c</code>');
		assert.equal(inline('<u>x</u>'), '<u>x</u>');
	});
	it('never lets text become a tag', () => {
		for (const bad of ['<script>alert(1)</script>', '<img src=x onerror=alert(1)>', '<a href="javascript:alert(1)">x</a>', '"><svg onload=1>']) {
			const out = inline(bad);
			assert.ok(!/<(script|img|svg|a )/i.test(out), out);
		}
		assert.equal(inline('<u onclick=1>x</u>').includes('<u'), false);
	});
	it('keeps a link only when it is http, https or inside the app', () => {
		assert.match(inline('[a](https://example.com/x?y=1&z=2)'), /<a href="https:\/\/example.com\/x\?y=1&amp;z=2" target="_blank" rel="noopener noreferrer"/);
		assert.match(inline('[a](/app/acme/wiki?page=1)'), /<a href="\/app\/acme\/wiki\?page=1" class=/);
		for (const bad of ['javascript:alert(1)', 'data:text/html,x', '//evil.example/x', 'ftp://x', 'vbscript:x']) assert.equal(inline(`[a](${bad})`), `[a](${bad})`, bad);
	});
	it('draws an image only from inside the app', () => {
		assert.match(inline('![pic](/api/v2/file)'), /<img src="\/api\/v2\/file" alt="pic"/);
		assert.doesNotMatch(inline('![pic](https://evil.example/x.png)'), /<img/);
		assert.match(inline('![pic](https://evil.example/x.png)'), /<a href="https:\/\/evil.example\/x.png"[^>]*>pic<\/a>/);
		assert.doesNotMatch(inline('![pic](javascript:alert(1))'), /<img|<a/);
	});
	it('does not read marks inside code', () => {
		assert.equal(inline('`**x**`'), '<code class="rounded bg-muted px-1 py-0.5 font-mono text-[0.9em]">**x**</code>');
	});
});

describe('render', () => {
	it('writes headings of six sizes', () => {
		for (let n = 1; n <= 6; n++) assert.match(render(`${'#'.repeat(n)} Title`), new RegExp(`<h${n} id="h-title"`));
		assert.doesNotMatch(render('####### seven'), /<h7/);
	});
	it('writes lists, to-dos, quotes and rules', () => {
		assert.match(render('- a\n- b'), /<ul class="my-2 list-disc pl-6"><li>a<\/li><li>b<\/li><\/ul>/);
		assert.match(render('1. a\n2. b'), /<ol[^>]*><li>a<\/li><li>b<\/li><\/ol>/);
		assert.match(render('- [x] done\n- [ ] open'), /checked[^]*open/);
		assert.match(render('> quoted'), /<blockquote[^>]*>[^]*quoted/);
		assert.match(render('---'), /<hr/);
	});
	it('writes code and equation blocks without reading their text', () => {
		const out = render('```js\n<b>**x**</b>\n```');
		assert.match(out, /<pre[^>]*data-lang="js"><code>&lt;b&gt;\*\*x\*\*&lt;\/b&gt;<\/code><\/pre>/);
		assert.match(render('$$\nx^2\n$$'), /<pre[^>]*>x\^2<\/pre>/);
	});
	it('writes a table', () => {
		const out = render('| a | b |\n| --- | --- |\n| 1 | **2** |');
		assert.match(out, /<th[^>]*>a<\/th><th[^>]*>b<\/th>/);
		assert.match(out, /<td[^>]*>1<\/td><td[^>]*><strong>2<\/strong><\/td>/);
	});
	it('writes a toggle and a table of contents', () => {
		assert.match(render('<details>\n<summary>More</summary>\n\nhidden **text**\n\n</details>'), /<details[^>]*><summary[^>]*>More<\/summary><div[^>]*>[^]*<strong>text<\/strong>/);
		const toc = render('[TOC]\n\n# One\n\n## Two');
		assert.match(toc, /<nav[^>]*>[^]*href="#h-one"[^]*href="#h-two"/);
	});
	it('keeps a paragraph of several lines together', () => {
		assert.equal(render('one\ntwo'), '<p class="my-2 leading-7">one<br>two</p>');
	});
	it('escapes raw html wherever it appears', () => {
		for (const src of ['<script>x</script>', '# <img src=x onerror=1>', '- <iframe src=x>', '> <svg onload=1>', '| <b> | x |\n| --- | --- |\n| <i> | y |']) {
			assert.doesNotMatch(render(src), /<(script|img|iframe|svg|b|i)[ >]/i, src);
		}
	});
});
