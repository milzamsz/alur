// The collaboration server against the real Go server. Run through ../../e2e/run.sh, which starts Go with the
// collaboration secrets and gives this script its address and log. It starts collaboration servers of its own, so it
// can stop and start one to prove that a restart loses nothing.
import { EDITOR_VERSION } from '../src/schema.mjs';
import { spawn } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { HocuspocusProvider, HocuspocusProviderWebsocket } from '@hocuspocus/provider';
import WebSocket from 'ws';
import * as Y from 'yjs';

const BASE = process.env.BASE_URL;
const LOG = process.env.SERVER_LOG;
const SECRET = process.env.COLLAB_INTERNAL_SECRET;
const PORT = 18092;
const check = (ok, m) => {
	if (!ok) {
		console.error('FAIL:', m);
		process.exit(1);
	}
	console.log('ok - collab: ' + m);
};
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const until = async (fn, ms, what) => {
	const end = Date.now() + ms;
	while (Date.now() < end) {
		if (await fn()) return;
		await sleep(50);
	}
	console.error('FAIL: timed out waiting for ' + what);
	process.exit(1);
};

// --- a person with a session, the way the browser has one
async function person(email) {
	const say = (msg) => readFileSync(LOG, 'utf8').split('\n').filter((l) => l.includes('"msg":"' + msg + '"') && l.includes('"email":"' + email + '"'));
	const send = (path, method = 'GET', body, cookie = '', csrf = '') =>
		fetch(BASE + path, { method, headers: { ...(body ? { 'Content-Type': 'application/json' } : {}), ...(cookie ? { Cookie: cookie } : {}), ...(csrf ? { 'X-CSRF-Token': csrf } : {}) }, body: body ? JSON.stringify(body) : undefined });
	await send('/api/v2/auth/magic-link', 'POST', { email });
	await sleep(300);
	const link = JSON.parse(say('magic link (dev)').at(-1)).link;
	const res = await send('/api/v2/auth/magic-link/consume', 'POST', { token: link.split('/').at(-1) });
	const cookie = res.headers.getSetCookie().map((c) => c.split(';')[0]).join('; ');
	const me = await (await send('/api/v2/me', 'GET', null, cookie)).json();
	const api = async (method, path, body) => {
		const r = await send('/api/v2' + path, method, body, cookie, me.csrf_token);
		return { status: r.status, body: r.status === 204 ? null : await r.json().catch(() => null) };
	};
	return { email, id: me.id, api, say };
}

// --- collaboration servers of our own
function startCollab() {
	const child = spawn(process.execPath, [fileURLToPath(new URL('../src/main.mjs', import.meta.url))], {
		env: { ...process.env, GO_URL: BASE, COLLAB_PORT: String(PORT), COLLAB_RECHECK_MS: '300' }, // the text is sent after 2 s of quiet
		stdio: ['ignore', 'pipe', 'inherit']
	});
	return new Promise((resolve, reject) => {
		child.stdout.on('data', (d) => d.toString().includes('listening') && resolve(child));
		child.on('exit', (c) => reject(new Error('the collaboration server exited with ' + c)));
	});
}
const stopCollab = (child) => new Promise((r) => (child.removeAllListeners('exit'), child.once('exit', r), child.kill('SIGTERM')));

function editor(token, page) {
	const doc = new Y.Doc();
	const ws = new HocuspocusProviderWebsocket({ url: 'ws://127.0.0.1:' + PORT + '?format=' + EDITOR_VERSION, WebSocketPolyfill: WebSocket });
	const state = { synced: false, failed: false, closed: null };
	const provider = new HocuspocusProvider({ websocketProvider: ws, name: 'page:' + page, document: doc, token, onSynced: () => (state.synced = true), onAuthenticationFailed: () => (state.failed = true), onClose: (e) => (state.closed = e?.event?.code ?? true) });
	provider.attach();
	const lines = () => doc.getXmlFragment('default').toArray().map((n) => n.toString().replace(/<[^>]+>/g, ''));
	return { doc, state, lines, destroy: () => (provider.destroy(), ws.destroy()) };
}
const append = (e, text) => {
	const p = new Y.XmlElement('paragraph');
	p.insert(0, [new Y.XmlText(text)]);
	e.doc.getXmlFragment('default').insert(e.doc.getXmlFragment('default').length, [p]);
};

// --- the scenario
const ada = await person('collab-ada@example.com');
const gus = await person('collab-gus@example.com');
check((await ada.api('POST', '/workspaces', { slug: 'collab-ws', name: 'Collab' })).status === 201, 'a workspace to work in');
await ada.api('POST', '/workspaces/collab-ws/projects', { identifier: 'DOC', name: 'Docs', visibility: 'private' });
const page = (await ada.api('POST', '/workspaces/collab-ws/projects/DOC/pages', { title: 'Spec', content: 'Seed one\nSeed two' })).body.id;
await ada.api('POST', '/workspaces/collab-ws/invitations', { email: gus.email, role: 'guest', projects: [{ project: 'DOC', role: 'viewer' }] });
await sleep(300);
const inviteToken = JSON.parse(gus.say('invitation (dev)').at(-1)).link.split('/').at(-1);
await gus.api('POST', '/invitations/accept', { token: inviteToken });

const tokenFor = async (who) => (await who.api('POST', '/workspaces/collab-ws/pages/' + page + '/collab-token')).body;
const adaToken = await tokenFor(ada);
const gusToken = await tokenFor(gus);
check(adaToken.can_edit === true && gusToken.can_edit === false, 'the owner may edit and the viewer guest may only watch, as the real Go server says');

let collab = await startCollab();
try {
	// the page starts from its text, once, and two people converge
	const a = editor(adaToken.token, page);
	await until(() => a.state.synced, 8000, 'the owner to sync');
	check(JSON.stringify(a.lines()) === JSON.stringify(['Seed one', 'Seed two']), 'a page nobody edited live starts from its text');
	const b = editor((await tokenFor(ada)).token, page);
	await until(() => b.state.synced, 8000, 'a second editor to sync');
	append(a, 'from the first editor');
	await until(() => b.lines().length === 3, 5000, 'the second editor to see it');
	append(b, 'from the second editor');
	await until(() => a.lines().length === 4 && JSON.stringify(a.lines()) === JSON.stringify(b.lines()), 5000, 'both to hold the same four lines');
	check(true, 'two editors converge through the real server');

	// the viewer sees it and cannot change it
	const g = editor(gusToken.token, page);
	await until(() => g.state.synced && g.lines().length === 4, 8000, 'the viewer to see the page');
	append(g, 'vandalism');
	await sleep(500);
	check(a.lines().length === 4 && !a.lines().includes('vandalism'), 'a viewer\'s change is not applied for anyone else');

	// the page's own text follows the live document, so history, search and the API see what people typed
	const pageNow = async () => (await ada.api('GET', '/workspaces/collab-ws/pages/' + page)).body;
	await until(async () => (await pageNow()).content === a.lines().join('\n\n'), 15000, "the page's text to follow the document");
	const synced = await pageNow();
	check(synced.version > 1 && synced.content.split('\n\n').length === 4, "the page's text follows the live document, and its version moves on: version " + synced.version);

	// someone Go does not know, or a token for nothing, is refused
	const intruder = editor('c1.not.a-token', page);
	await until(() => intruder.state.failed, 8000, 'the refusal of a forged token');
	check(!intruder.state.synced, 'a forged token is refused');
	const wrongPage = editor(adaToken.token, '44444444-4444-4444-4444-444444444444');
	await until(() => wrongPage.state.failed, 8000, 'the refusal of a token for another page');
	check(true, 'a token is refused for a page it was not issued for');

	// a restart loses nothing
	const before = JSON.stringify(a.lines());
	a.destroy(); b.destroy(); g.destroy();
	await sleep(300);
	await stopCollab(collab);
	collab = await startCollab();
	const c = editor((await tokenFor(ada)).token, page);
	await until(() => c.state.synced, 8000, 'an editor to sync after the restart');
	check(JSON.stringify(c.lines()) === before, 'after the collaboration server restarted, the page is as it was: ' + c.lines().length + ' lines, the seed not repeated');

	// removing the guest from the workspace ends their connection: the server asks Go again while it is open
	const g2 = editor((await tokenFor(gus)).token, page);
	await until(() => g2.state.synced, 8000, 'the guest to connect again');
	const members = (await ada.api('GET', '/workspaces/collab-ws/members')).body.items;
	const guest = members.find((m) => m.email === gus.email);
	check((await ada.api('DELETE', '/workspaces/collab-ws/members/' + guest.user_id)).status === 204, 'the guest is removed from the workspace');
	await until(() => g2.state.closed !== null, 8000, 'the guest\'s connection to be closed');
	check(true, 'a connection that lost access is closed while it is open');
	const late = editor(gusToken.token, page);
	await until(() => late.state.failed, 8000, 'the refusal of the removed guest');
	check(true, 'a token held by someone who was removed opens nothing');
	c.destroy(); g2.destroy(); late.destroy();

	// what Go holds is Yjs data it never reads: the snapshot and updates rebuild the same document
	const state = await (await fetch(BASE + '/internal/collab/workspaces/' + (await wsId(ada)) + '/pages/' + page + '/state', { headers: { Authorization: 'Bearer ' + SECRET } })).json();
	const rebuilt = new Y.Doc();
	if (state.snapshot) Y.applyUpdate(rebuilt, Buffer.from(state.snapshot, 'base64'));
	for (const u of state.updates) Y.applyUpdate(rebuilt, Buffer.from(u.update, 'base64'));
	check(rebuilt.getXmlFragment('default').length === 4, 'what Go stored rebuilds the document by itself');

	// a change to the text made through the API is the truth: the live document is thrown away and editors start again from it
	const d = editor((await tokenFor(ada)).token, page);
	await until(() => d.state.synced, 8000, 'an editor to join before the API edit');
	const cur = await pageNow();
	const patch = await ada.api('PATCH', '/workspaces/collab-ws/pages/' + page, { base_version: cur.version, content: 'replaced through the API' });
	check(patch.status === 200, 'the text is changed through the API');
	await until(() => d.state.closed !== null, 8000, 'the open editor to be sent away');
	const f = editor((await tokenFor(ada)).token, page);
	await until(() => f.state.synced, 8000, 'an editor to join after the API edit');
	check(JSON.stringify(f.lines()) === JSON.stringify(['replaced through the API']), 'editors start again from the text the API set, not from the old live document');
	await sleep(3500); // longer than the wait before text is sent: the old document must not write itself back
	check((await pageNow()).content === 'replaced through the API', 'the old live document did not overwrite the new text');
	d.destroy(); f.destroy();
} finally {
	await stopCollab(collab).catch(() => {});
}
async function wsId(who) {
	return (await who.api('GET', '/workspaces')).body.items.find((w) => w.slug === 'collab-ws').id;
}
console.log('collab integration passed');
process.exit(0);
