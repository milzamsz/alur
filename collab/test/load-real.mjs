// A load test of live editing against the real thing: the Go server and PostgreSQL, with the editors connected through
// Go's /collab, as browsers are. Run it with e2e/load.sh, which starts both. Three people share many pages; on each page
// several editors connect and type. Measured: how long a change takes to reach the others, and how long until the
// page's own text (what history, search and the API read) has caught up.
//   node test/load-real.mjs [pages=20] [editors=5] [rounds=3]
import { readFileSync } from 'node:fs';
import { HocuspocusProvider, HocuspocusProviderWebsocket } from '@hocuspocus/provider';
import WebSocket from 'ws';
import * as Y from 'yjs';

const BASE = process.env.BASE_URL;
const LOG = process.env.SERVER_LOG;
const [pages = 20, editors = 5, rounds = 3] = process.argv.slice(2).map(Number);
const maxMs = Number(process.env.LOAD_MAX_MS ?? 5000);
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const until = async (fn, ms, what) => {
	const end = Date.now() + ms;
	while (Date.now() < end) {
		if (await fn()) return;
		await sleep(25);
	}
	throw new Error('timed out waiting for ' + what);
};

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
	return { email, api, say };
}

const ada = await person('load-ada@example.com');
const others = [await person('load-bob@example.com'), await person('load-cy@example.com')];
if ((await ada.api('POST', '/workspaces', { slug: 'load-ws', name: 'Load' })).status !== 201) throw new Error('no workspace');
await ada.api('POST', '/workspaces/load-ws/projects', { identifier: 'LD', name: 'Load' });
for (const o of others) {
	await ada.api('POST', '/workspaces/load-ws/invitations', { email: o.email, role: 'member' });
	await sleep(300);
	const t = JSON.parse(o.say('invitation (dev)').at(-1)).link.split('/').at(-1);
	await o.api('POST', '/invitations/accept', { token: t });
}
const people = [ada, ...others];
const ids = [];
for (let p = 0; p < pages; p++) ids.push((await ada.api('POST', '/workspaces/load-ws/projects/LD/pages', { title: 'Page ' + p, content: 'seed ' + p })).body.id);

const t0 = Date.now();
const wsUrl = BASE.replace(/^http/, 'ws') + '/collab';
const rooms = [];
for (const [p, page] of ids.entries()) {
	const eds = [];
	for (let e = 0; e < editors; e++) {
		const who = people[(p + e) % people.length];
		const tok = (await who.api('POST', '/workspaces/load-ws/pages/' + page + '/collab-token')).body.token;
		const doc = new Y.Doc();
		const ws = new HocuspocusProviderWebsocket({ url: wsUrl, WebSocketPolyfill: WebSocket });
		const state = { synced: false, failed: false };
		const provider = new HocuspocusProvider({ websocketProvider: ws, name: 'page:' + page, document: doc, token: tok, onSynced: () => (state.synced = true), onAuthenticationFailed: () => (state.failed = true) });
		provider.attach();
		eds.push({ doc, state, destroy: () => (provider.destroy(), ws.destroy()), text: () => doc.getXmlFragment('default').toArray().map((n) => n.toString().replace(/<[^>]+>/g, '')).join('\n') });
	}
	rooms.push({ page, eds });
}
const all = rooms.flatMap((r) => r.eds);
await until(() => all.every((e) => e.state.synced || e.state.failed), 120_000, 'every connection to answer');
if (all.some((e) => e.state.failed)) throw new Error(all.filter((e) => e.state.failed).length + ' connections were refused');
const connectMs = Date.now() - t0;

const append = (e, text) => {
	const p = new Y.XmlElement('paragraph');
	p.insert(0, [new Y.XmlText(text)]);
	e.doc.getXmlFragment('default').insert(e.doc.getXmlFragment('default').length, [p]);
};
const lat = [];
for (let r = 0; r < rounds; r++) {
	await Promise.all(rooms.map(async (room, p) => {
		const writer = room.eds[r % editors];
		const mark = `r${r}p${p}`;
		const start = performance.now();
		append(writer, mark);
		for (const other of room.eds) if (other !== writer) {
			await until(() => other.text().includes(mark), maxMs * 4, `a change on page ${p} to reach everyone`);
			lat.push(performance.now() - start);
		}
	}));
}
lat.sort((a, b) => a - b);
const q = (f) => lat[Math.min(lat.length - 1, Math.floor(lat.length * f))];

// The page's own text catches up with the live document (it is sent after 2 s of quiet).
const tText = performance.now();
await until(async () => {
	const got = await Promise.all(rooms.map(async (room) => (await ada.api('GET', '/workspaces/load-ws/pages/' + room.page)).body.content));
	return rooms.every((room, i) => got[i] === room.eds[0].text());
}, 60_000, "every page's text to follow its document");
const textMs = Math.round(performance.now() - tText);

for (const room of rooms) if (new Set(room.eds.map((e) => e.text())).size !== 1) throw new Error('page ' + room.page + ' did not converge');
console.log(JSON.stringify({ pages, editors, connections: all.length, connect_ms: connectMs, changes: lat.length, p50_ms: Math.round(q(0.5)), p95_ms: Math.round(q(0.95)), max_ms: Math.round(lat.at(-1)), page_text_caught_up_ms_after_last_change: textMs }));
for (const e of all) e.destroy();
process.exit(lat.at(-1) > maxMs ? (console.error(`the slowest change took ${Math.round(lat.at(-1))} ms, over ${maxMs} ms`), 1) : 0);
