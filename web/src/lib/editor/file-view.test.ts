// @ts-nocheck -- runs under node:test, and this project carries no node typings
import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { EditorState } from '@tiptap/pm/state';
import { Node } from '@tiptap/pm/model';
import { schema, markdownToJSON } from './schema.mjs';
import { fileViewPlugin } from './file-view.ts';

const id = (n) => `0a1b2c3d-1111-4222-8333-44445555666${n}`;
const url = (n) => `/api/v2/workspaces/acme/pages/p/files/${id(n)}/content`;

// the decorations the plugin puts on a text, as [from, to, class or kind of widget]
function decorate(markdown, files) {
	const doc = Node.fromJSON(schema, markdownToJSON(markdown));
	const plugin = fileViewPlugin({ files: () => files, removed: 'File removed' });
	const state = EditorState.create({ doc, plugins: [plugin] });
	return plugin.props.decorations(state).find().map((d) => ({ from: d.from, to: d.to, class: d.type.attrs?.class, note: d.type.attrs?.['data-note'], size: d.type.attrs?.['data-size'], widget: !!d.type.toDOM }));
}

describe('the file layer of the editor', () => {
	it('draws a card with the size for a file that is listed', () => {
		const d = decorate(`[report.pdf](${url(1)})`, [{ id: id(1), size: 2048 }]);
		assert.equal(d.length, 1);
		assert.equal(d[0].class, 'file-card');
		assert.equal(d[0].size, '2.0 KB');
	});
	it('adds one player under a media file and none for another file', () => {
		const media = decorate(`[clip.mp4](${url(1)})`, [{ id: id(1), size: 5 }]);
		assert.equal(media.filter((x) => x.widget).length, 1);
		assert.equal(decorate(`[clip.pdf](${url(1)})`, [{ id: id(1), size: 5 }]).filter((x) => x.widget).length, 0);
	});
	it('says "File removed" for a link whose file is not in the loaded list', () => {
		const d = decorate(`[old.pdf](${url(1)})`, [{ id: id(2), size: 1 }]);
		assert.equal(d[0].class, 'file-card file-gone-link');
		assert.equal(d[0].note, 'File removed');
		assert.equal(decorate(`[clip.mp4](${url(1)})`, []).filter((x) => x.widget).length, 0); // no player for a file that is gone
	});
	it('hides a picture whose file is gone and says so in its place', () => {
		const d = decorate(`![shot.png](${url(1)})`, []);
		assert.deepEqual(d.map((x) => x.class ?? (x.widget ? 'widget' : '')).sort(), ['file-gone', 'widget']);
	});
	it('says nothing is gone while the list is not loaded, and leaves other links alone', () => {
		assert.equal(decorate(`[old.pdf](${url(1)}) ![shot.png](${url(2)})`, undefined).filter((x) => x.class?.includes('gone')).length, 0);
		assert.deepEqual(decorate('[x](https://example.com/a.pdf) ![y](https://example.com/y.png)', []), []);
	});
});
