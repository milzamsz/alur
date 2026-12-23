// @ts-nocheck -- runs under node:test, and this project carries no node typings
import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { markdownToJSON, jsonToMarkdown, legacyToMarkdown } from './schema.mjs';
import { fileId } from '../files/kind.ts';

// The text of an uploaded file is plain Markdown: the editor draws cards and players from it, and writes nothing else.
const id = '0a1b2c3d-1111-4222-8333-444455556666';
const url = `/api/v2/workspaces/acme/projects/web/work-items/12/attachments/${id}/content`;
const pageUrl = `/api/v2/workspaces/acme/pages/${id}/files/${id}/content`;
const rt = (src) => jsonToMarkdown(markdownToJSON(legacyToMarkdown(src)));
const find = (node, test, out = []) => {
	if (test(node)) out.push(node);
	(node.content ?? []).forEach((c) => find(c, test, out));
	return out;
};

describe('uploaded files in Markdown', () => {
	it('keeps a picture as ![name](address)', () => {
		const src = `![photo.png](${url})`;
		assert.equal(rt(src), src);
		const [img] = find(markdownToJSON(src), (n) => n.type === 'image');
		assert.equal(img.attrs.src, url);
		assert.equal(fileId(img.attrs.src), id);
	});
	it('keeps a plain file as [name](address)', () => {
		const src = `[report.pdf](${url})`;
		assert.equal(rt(src), src);
		const [text] = find(markdownToJSON(src), (n) => n.type === 'text');
		assert.equal(text.text, 'report.pdf');
		assert.equal(fileId(text.marks[0].attrs.href), id);
	});
	it('keeps a media file as a link too: the player is drawn by the editor', () => {
		for (const name of ['clip.mp4', 'song.mp3']) assert.equal(rt(`[${name}](${pageUrl})`), `[${name}](${pageUrl})`);
	});
	it('keeps several files in one text, each its own line or sharing one', () => {
		const src = `Spec:\n\n[a.pdf](${url})\n\n![b.png](${pageUrl})`;
		assert.equal(rt(src), src);
		assert.equal(rt(`[a.pdf](${url}) [b.pdf](${pageUrl})`), `[a.pdf](${url}) [b.pdf](${pageUrl})`);
	});
	it('leaves a link to a file that is gone as it is (the editor says "File removed")', () => {
		const gone = `[old.pdf](${url}) and ![gone.png](${pageUrl})`;
		assert.equal(rt(gone), gone);
	});
	it('writes the same text for a file link the editor inserts as for one typed by hand', () => {
		const inserted = { type: 'doc', content: [{ type: 'paragraph', content: [
			{ type: 'text', text: 'report.pdf', marks: [{ type: 'link', attrs: { href: url } }] },
			{ type: 'text', text: ' ' },
			{ type: 'image', attrs: { src: pageUrl, alt: 'b.png' } }
		] }] };
		assert.equal(jsonToMarkdown(inserted).trim(), `[report.pdf](${url}) ![b.png](${pageUrl})`);
	});
	it('reads a link that holds a file name with brackets replaced by spaces', () => {
		const src = `[a  1  b.pdf](${url})`;
		assert.equal(rt(src), src);
	});
	it('keeps the address of a file a new item has not uploaded yet until it is replaced', () => {
		const src = '[draft.pdf](blob:http://localhost/1234-5678)\n\n![p.png](blob:http://localhost/aaaa)';
		assert.equal(rt(src), src);
	});
});
