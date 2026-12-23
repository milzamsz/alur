import assert from 'node:assert/strict';
import { afterEach, describe, it } from 'node:test';
import * as Y from 'yjs';
import { RESET_REASON, REVOKED_REASON, createCollab, goClient, seedFragment, textOf } from '../src/collab.mjs';
import { OTHER_PAGE, PAGE, SECRET, WS_ID, editor, fakeGo, quietFor, until } from './helpers.mjs';

const open = [];
afterEach(async () => {
	while (open.length) await open.pop()();
});

async function boot(opts = {}, goFake) {
	const go = goFake ?? fakeGo();
	if (!goFake) {
		await go.start();
		open.push(() => go.stop());
	}
	const collab = createCollab({ go: goClient({ url: go.url, secret: SECRET }), secret: SECRET, textRetryMs: [30, 60, 120], debounce: 50, maxDebounce: 200, recheckMs: 0, retryMs: [20, 40, 80], ...opts });
	const address = await collab.start();
	open.push(() => collab.stop());
	const url = 'ws://127.0.0.1:' + address.port;
	const join = (token, o) => {
		const e = editor(url, token, o);
		open.push(async () => e.destroy());
		return e;
	};
	return { go, collab, url, join };
}

describe('collaboration server', () => {
	it('two editors converge on what each types', async () => {
		const { go, join } = await boot();
		const a = join(go.token('ada')), b = join(go.token('bob'));
		await until(() => a.state.synced && b.state.synced, 5000, 'both to sync');
		a.type('Hello');
		await until(() => b.text() === 'Hello', 3000, 'bob to see ada');
		b.type(', world');
		await until(() => a.text() === 'Hello, world', 3000, 'ada to see bob');
		a.type('!'); b.type('?'); // at the same moment
		await until(() => a.text() === b.text() && a.text().length === 'Hello, world'.length + 2, 3000, 'concurrent edits to converge');
	});

	it('refuses an editor that does not say it speaks the format of the document', async () => {
		const { go, join } = await boot();
		for (const format of ['', '2']) {
			const old = join(go.token('ada'), { format });
			await until(() => old.state.failed, 5000, 'the refusal');
			assert.equal(old.state.failed, 'editor outdated');
			assert.ok(!old.state.synced);
		}
		const current = join(go.token('ada'));
		await until(() => current.state.synced, 5000, 'sync');
	});

	it('refuses someone Go does not allow, and tells nothing of the page', async () => {
		const { go, join } = await boot();
		const stranger = join('not-a-token');
		await until(() => stranger.state.failed, 5000, 'the refusal');
		assert.ok(!stranger.state.synced);
		const wrongPage = join(go.token('ada', { page: OTHER_PAGE }));
		await until(() => wrongPage.state.failed, 5000, 'the refusal of a token for another page');
		const notAPage = join(go.token('ada'), { page: 'not-a-uuid' });
		await until(() => notAPage.state.failed, 5000, 'the refusal of a name that is not a page');
		assert.equal(go.updates.length, 0);
	});

	it('holds one person to a number of open connections, and lets another in', async () => {
		const { go, join } = await boot({ maxPerUser: 2 });
		const t = go.token('ada');
		const a1 = join(t), a2 = join(t);
		await until(() => a1.state.synced && a2.state.synced, 5000, 'two connections');
		const a3 = join(t);
		await until(() => a3.state.failed, 5000, 'the third to be refused');
		assert.ok(!a3.state.synced);
		const bob = join(go.token('bob'));
		await until(() => bob.state.synced, 5000, 'someone else to be let in');
		a1.destroy();
		const a4 = join(t); // one is closed: there is room again
		await until(() => a4.state.synced, 5000, 'a connection to be let in after one closed');
	});

	it('shows others who is here under the name Go gave, and drops whatever else a client puts in its presence', async () => {
		const { go, join } = await boot();
		const ada = join(go.token('ada', { name: 'Ada Lovelace' })), bob = join(go.token('bob', { name: 'Bob' }));
		await until(() => ada.state.synced && bob.state.synced, 5000, 'both to sync');
		ada.provider.setAwarenessField('user', { name: 'Not Ada <b>', color: 'red;background:url(x)' });
		ada.provider.setAwarenessField('cursor', { anchor: 3, head: 5 });
		ada.provider.setAwarenessField('payload', 'x'.repeat(5000));
		await until(() => [...bob.provider.awareness.getStates().values()].some((s) => s.user?.name === 'Ada Lovelace'), 5000, 'bob to see ada');
		const seen = [...bob.provider.awareness.getStates().values()].find((s) => s.user?.name === 'Ada Lovelace');
		assert.match(seen.user.color, /^#[0-9a-f]{6}$/);
		assert.deepEqual(seen.cursor, { anchor: 3, head: 5 });
		assert.equal(seen.payload, undefined);
		// a cursor that is not small is dropped, the person still shows
		ada.provider.setAwarenessField('cursor', { anchor: 'x'.repeat(2000), head: 1 });
		await until(() => { const s = [...bob.provider.awareness.getStates().values()].find((x) => x.user?.name === 'Ada Lovelace'); return s && s.cursor === undefined; }, 5000, 'the large cursor to be dropped');
	});

	it('drops presence updates a connection sends faster than a person could, and takes them again after a pause', async () => {
		const { go, join } = await boot({ awarenessBurst: 5, awarenessPerSecond: 10 });
		const ada = join(go.token('ada', { name: 'Ada' })), bob = join(go.token('bob', { name: 'Bob' }));
		await until(() => ada.state.synced && bob.state.synced, 5000, 'both to sync');
		const seen = new Set();
		bob.provider.awareness.on('change', () => {
			for (const s of bob.provider.awareness.getStates().values()) if (s.user?.name === 'Ada' && s.cursor) seen.add(s.cursor.anchor);
		});
		for (let i = 1; i <= 150; i++) {
			ada.provider.setAwarenessField('cursor', { anchor: i, head: i });
			await quietFor(3); // not one burst the client would merge: one update after another
		}
		await quietFor(300);
		assert.ok(seen.size >= 1 && seen.size <= 25, `${seen.size} of 150 updates got through`);
		await quietFor(800); // the allowance is back
		ada.provider.setAwarenessField('cursor', { anchor: 999, head: 999 });
		await until(() => seen.has(999), 3000, 'an update after a pause to get through');
	});

	it('lets a viewer watch and never change', async () => {
		const { go, join } = await boot();
		const ada = join(go.token('ada')), viewer = join(go.token('vic', { edit: false }));
		await until(() => ada.state.synced && viewer.state.synced, 5000, 'sync');
		ada.type('Draft');
		await until(() => viewer.text() === 'Draft', 3000, 'the viewer to see the draft');
		viewer.type(' vandalism'); // local only: the server must not apply it, store it or tell anyone
		await quietFor(400);
		assert.equal(ada.text(), 'Draft', 'a viewer changed the document');
		const stored = go.load().getText('t').toString();
		assert.equal(stored, 'Draft', 'a viewer\'s edit reached storage');
	});

	it('keeps the document across a restart, and starts a page from its text exactly once', async () => {
		const go = fakeGo();
		await go.start();
		open.push(() => go.stop());
		go.seed = 'First line\n\nSecond line';

		let run = await boot({}, go);
		const a = run.join(go.token('ada'));
		await until(() => a.state.synced, 5000, 'sync');
		assert.equal(textOf(a.doc), 'First line\n\nSecond line', 'seeded from the page text');
		a.doc.getXmlFragment('default').toArray()[1].insert(0, [new Y.XmlText('++ ')]); // an edit inside the seed
		await until(() => go.updates.length >= 2, 3000, 'the seed and the edit to be stored');
		a.destroy();
		await open.pop()(); // stop the collaboration server (stores what is pending)

		const stored = go.updates.length;
		// a new collaboration server, a new editor: the same document, the seed not repeated
		run = await boot({}, go);
		const b = run.join(go.token('bob'));
		await until(() => b.state.synced, 5000, 'sync after the restart');
		assert.equal(textOf(b.doc), 'First line\n\n++ Second line');
		assert.equal(b.doc.getXmlFragment('default').length, 2, 'the seed came back twice');
		await quietFor(300);
		assert.equal(go.updates.length, stored, 'loading a stored document stored it again');
	});

	it('turns a document made of lines into nodes, once, before anyone joins', async () => {
		const go = fakeGo();
		await go.start();
		open.push(() => go.stop());
		// what the old editor stored: a paragraph for each line of Markdown, as plain text, and no format mark
		const old = new Y.Doc();
		for (const line of ['# Plan', '', 'Some **bold** words', 'a second line', '- one', '- two', '| a | b |', '| --- | --- |', '| 1 | 2 |']) {
			const p = new Y.XmlElement('paragraph');
			if (line) p.insert(0, [new Y.XmlText(line)]);
			old.getXmlFragment('default').insert(old.getXmlFragment('default').length, [p]);
		}
		go.updates.push({ seq: ++go.seq, update: Buffer.from(Y.encodeStateAsUpdate(old)).toString('base64') });

		const run = await boot({}, go);
		const a = run.join(go.token('ada'));
		await until(() => a.state.synced, 5000, 'sync');
		const names = a.doc.getXmlFragment('default').toArray().map((n) => n.nodeName);
		assert.deepEqual(names, ['heading', 'paragraph', 'paragraph', 'bulletList', 'table'], 'the lines became a heading, two paragraphs, a list and a table');
		assert.equal(textOf(a.doc), '# Plan\n\nSome **bold** words\n\na second line\n\n- one\n- two\n\n| a   | b   |\n| --- | --- |\n| 1   | 2   |');
		const stored = go.updates.length;
		a.destroy();
		await until(() => run.collab.server.hocuspocus.getDocumentsCount() === 0, 5000, 'the document to unload');
		const b = run.join(go.token('bob'));
		await until(() => b.state.synced, 5000, 'sync again');
		await quietFor(200);
		assert.equal(go.updates.length, stored, 'a document that is already in nodes is not converted again');
		assert.equal(b.doc.getXmlFragment('default').length, 5);
		assert.equal(go.texts.filter((t) => t.converted).length, 1, 'the first text after the conversion says so, once');
	});

	it('stores updates in the order they happened, and folds them into a snapshot', async () => {
		const { go, collab, join } = await boot({ compactAfter: 5 });
		const a = join(go.token('ada'));
		await until(() => a.state.synced, 5000, 'sync');
		for (const word of ['a', 'b', 'c', 'd', 'e', 'f', 'g', 'h']) {
			a.type(word);
			await quietFor(15);
		}
		await until(() => go.snapshot !== null, 5000, 'a snapshot');
		const seqs = go.calls.filter(([, p]) => p.endsWith('/updates')).length;
		assert.ok(seqs >= 8, 'every change was stored: ' + seqs);
		a.destroy();
		await until(() => collab.server.hocuspocus.getDocumentsCount() === 0, 5000, 'the document to unload');
		assert.equal(go.load().getText('t').toString(), 'abcdefgh', 'snapshot plus the updates after it is the whole document');
		assert.ok(go.updates.length < 8, 'folded updates are gone: ' + go.updates.length);
	});

	it('keeps editors working while Go is unreachable, and stores everything when it is back', async () => {
		const { go, join } = await boot({ retryMs: [30, 60, 120, 240, 480, 960], debounce: 80 });
		const a = join(go.token('ada')), b = join(go.token('bob'));
		await until(() => a.state.synced && b.state.synced, 5000, 'sync');
		go.down = true;
		a.type('while down');
		await until(() => b.text() === 'while down', 3000, 'bob to see it with Go down');
		await quietFor(150);
		go.down = false;
		await until(() => go.load().getText('t').toString() === 'while down', 8000, 'the edit to reach storage after Go is back');
	});

	it('does not lose a change when every attempt to store it failed: it is sent later, even from a document that has gone', async () => {
		const { go, collab, join } = await boot({ retryMs: [10, 20], flushRetryMs: [50, 100], debounce: 40 });
		const a = join(go.token('ada'));
		await until(() => a.state.synced, 5000, 'sync');
		const stored = go.updates.length; // the document's own format mark was stored when it was opened
		go.down = true;
		a.type('typed while Go was down');
		await quietFor(300); // the first attempts (10 ms, 20 ms) are over: nothing more was stored
		assert.equal(go.updates.length, stored);
		a.destroy(); // the editor leaves while Go is still down: the document is unloaded from memory
		await until(() => collab.server.hocuspocus.getDocumentsCount() === 0, 5000, 'the document to unload');
		go.down = false;
		await until(() => go.load().getText('t').toString() === 'typed while Go was down', 5000, 'the change to be sent after Go was back');
	});

	it('sends what is left when the server is stopped', async () => {
		const { go, collab, join } = await boot({ retryMs: [10], flushRetryMs: [60_000], debounce: 40 }); // a background retry that would be far too late
		const a = join(go.token('ada'));
		await until(() => a.state.synced, 5000, 'sync');
		go.down = true;
		a.type('last words');
		await quietFor(200);
		go.down = false;
		await collab.stop(); // the last try is made here
		assert.equal(go.load().getText('t').toString(), 'last words');
	});

	it('keeps the page text in step with the document, credited to whoever changed it last', async () => {
		const { go, join } = await boot();
		const ada = join(go.token('ada')), bob = join(go.token('bob'));
		await until(() => ada.state.synced && bob.state.synced, 5000, 'sync');
		ada.line('first line');
		await until(() => go.texts.at(-1)?.text === 'first line', 5000, 'the text to reach Go');
		assert.equal(go.texts.at(-1).user_id, 'ada');
		bob.line('second line');
		await until(() => go.texts.at(-1)?.text === 'first line\n\nsecond line', 5000, 'the second line to reach Go');
		assert.equal(go.texts.at(-1).user_id, 'bob', 'the text is credited to the person who changed it last');
	});

	it('sends the text of a page that was edited while Go was down once Go is back', async () => {
		const { go, collab, join } = await boot({ textRetryMs: [30, 60, 120] });
		const a = join(go.token('ada'));
		await until(() => a.state.synced, 5000, 'sync');
		go.down = true;
		a.line('typed while down');
		await quietFor(400);
		assert.equal(go.texts.length, 0);
		go.down = false;
		await until(() => go.texts.at(-1)?.text === 'typed while down', 5000, 'the text to be sent after Go was back');
		a.destroy();
		await until(() => collab.server.hocuspocus.getDocumentsCount() === 0, 5000, 'the document to unload');
	});

	it('throws a document away when Go says so: editors are sent away, and nothing more of it is stored', async () => {
		const { go, collab, join } = await boot();
		const a = join(go.token('ada'));
		await until(() => a.state.synced, 5000, 'sync');
		a.line('about to be replaced');
		await until(() => go.updates.length > 0 && go.texts.length > 0, 5000, 'the change to be stored');
		const stored = go.updates.length, texts = go.texts.length;
		const reset = (secret, document) => fetch(collab.server.httpURL + '/internal/reset', { method: 'POST', headers: { Authorization: 'Bearer ' + secret, 'Content-Type': 'application/json' }, body: JSON.stringify({ document }) });
		// not without the secret, and not for something that is not a page
		assert.equal((await reset('wrong' + SECRET, 'page:' + PAGE)).status, 404);
		assert.equal((await reset(SECRET, 'page:not-a-uuid')).status, 400);
		assert.equal((await reset(SECRET, 'other:' + PAGE)).status, 400);
		await quietFor(200);
		assert.equal(a.state.closed, null, 'a refused reset closed a connection');
		assert.equal((await reset(SECRET, 'page:' + PAGE)).status, 200);
		await until(() => a.state.closed !== null, 3000, 'the editor to be sent away');
		assert.equal(a.state.closed, RESET_REASON, 'the editor must be told to start over, not just that the connection closed');
		await until(() => collab.server.hocuspocus.getDocumentsCount() === 0, 5000, 'the document to unload');
		await quietFor(300);
		assert.equal(go.updates.length, stored, 'the discarded document stored more');
		assert.equal(go.texts.length, texts, 'the discarded document sent its text');
	});

	it('does not let a document that was thrown away overwrite the new text with its old one', async () => {
		// a long wait before the text is sent, so that the reset arrives while the last change is stored but its text is not yet sent
		const { go, collab, join } = await boot({ debounce: 600, maxDebounce: 5000 });
		const a = join(go.token('ada'));
		await until(() => a.state.synced, 5000, 'sync');
		a.line('typed just before the reset');
		await until(() => go.updates.length >= 1, 3000, 'the change to be stored');
		assert.equal(go.texts.length, 0, 'the text must not have been sent yet for this test to mean anything');
		const res = await fetch(collab.server.httpURL + '/internal/reset', { method: 'POST', headers: { Authorization: 'Bearer ' + SECRET, 'Content-Type': 'application/json' }, body: JSON.stringify({ document: 'page:' + PAGE }) });
		assert.equal(res.status, 200);
		await until(() => collab.server.hocuspocus.getDocumentsCount() === 0, 5000, 'the document to unload');
		await quietFor(1000); // longer than the store wait
		assert.equal(go.texts.length, 0, 'the old live text was sent to Go after the reset: it would overwrite the new text');
	});

	it('answers a health check', async () => {
		const { collab } = await boot();
		const res = await fetch(collab.server.httpURL + '/healthz');
		assert.equal(res.status, 200);
		assert.deepEqual(await res.json(), { ok: true });
	});

	it('closes a connection whose access was taken away, and makes a connection read-only when editing was', async () => {
		const { go, collab, join } = await boot();
		const ada = join(go.token('ada')), bob = join(go.token('bob')), cy = join(go.token('cy'));
		await until(() => ada.state.synced && bob.state.synced && cy.state.synced, 5000, 'sync');
		go.access.set('bob', { can_view: false, can_edit: false });
		go.access.set('cy', { can_view: true, can_edit: false });
		await collab.recheck();
		await until(() => bob.state.closed !== null, 3000, 'bob to be disconnected');
		assert.equal(bob.state.closed, REVOKED_REASON);
		cy.type('after losing edit');
		await quietFor(300);
		assert.equal(ada.text(), '', 'someone who lost edit access still changed the page');
		ada.type('still works');
		await until(() => cy.text().includes('still works'), 3000, 'cy to keep watching'); // cy's own unsent edit is also in cy's document
		// Go unreachable during a recheck changes nothing
		go.down = true;
		await collab.recheck();
		go.down = false;
		assert.ok(collab.server.hocuspocus.getConnectionsCount() >= 2);
	});

	it('shows Go the secret on every call and nothing else', async () => {
		const { go, join } = await boot();
		const a = join(go.token('ada'));
		await until(() => a.state.synced, 5000, 'sync');
		a.type('x');
		await until(() => go.updates.length > 0, 3000, 'a stored update');
		assert.equal(go.bad, 0, 'a call without the secret reached Go');
		const wrong = goClient({ url: go.url, secret: 'wrong' + SECRET });
		await assert.rejects(() => wrong.state(WS_ID, PAGE), (e) => e.status === 404);
	});

	it('seeds and reads text the way the editor does', () => {
		const doc = new Y.Doc();
		seedFragment(doc, 'one\n\nthree');
		assert.equal(doc.getXmlFragment('default').length, 2);
		assert.equal(textOf(doc), 'one\n\nthree');
	});
});
