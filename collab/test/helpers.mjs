// A stand-in for the Go server's internal API, and editors that connect the way the browser does.
import { EDITOR_VERSION } from '../src/schema.mjs';
import http from 'node:http';
import { HocuspocusProvider, HocuspocusProviderWebsocket } from '@hocuspocus/provider';
import WebSocket from 'ws';
import * as Y from 'yjs';

export const SECRET = 's'.repeat(40);
export const WS_ID = '11111111-1111-1111-1111-111111111111';
export const PAGE = '22222222-2222-2222-2222-222222222222';
export const OTHER_PAGE = '33333333-3333-3333-3333-333333333333';

export const until = async (fn, ms = 5000, what = 'a condition') => {
	const end = Date.now() + ms;
	while (Date.now() < end) {
		if (await fn()) return;
		await new Promise((r) => setTimeout(r, 20));
	}
	throw new Error('timed out waiting for ' + what);
};
export const quietFor = (ms) => new Promise((r) => setTimeout(r, ms));

export function fakeGo() {
	const s = {
		tokens: new Map(), // token -> { user_id, name, can_edit, page } or null for refused
		access: new Map(), // user -> { can_view, can_edit }
		seq: 0,
		updates: [], // { seq, update (b64) }
		snapshot: null,
		uptoSeq: 0,
		seed: '',
		down: false,
		calls: [], // [method, path]
		texts: [], // what Go was told the page's text is, and for whom
		bad: 0
	};
	s.server = http.createServer(async (req, res) => {
		const chunks = [];
		for await (const c of req) chunks.push(c);
		const body = chunks.length ? JSON.parse(Buffer.concat(chunks).toString()) : null;
		const send = (code, obj) => (res.writeHead(code, { 'Content-Type': 'application/json' }), res.end(obj === undefined ? '' : JSON.stringify(obj)));
		if (req.headers.authorization !== 'Bearer ' + SECRET) return (s.bad++, send(404, { error: { code: 'not_found' } }));
		s.calls.push([req.method, req.url]);
		if (s.down) return send(503, { error: { code: 'internal' } });
		const path = req.url.replace('/internal/collab', '');
		if (path === '/authenticate') {
			const t = s.tokens.get(body.token);
			if (!t || body.document !== 'page:' + t.page) return send(403, { error: { code: 'forbidden' } });
			return send(200, { user_id: t.user_id, name: t.name, workspace_id: WS_ID, page_id: t.page, can_edit: t.can_edit });
		}
		if (path === '/recheck') return send(200, s.access.get(body.user_id) ?? { can_view: true, can_edit: true });
		if (path.endsWith('/state')) {
			return send(200, { snapshot: s.snapshot, upto_seq: s.uptoSeq, updates: s.updates.filter((u) => u.seq > s.uptoSeq), seed: s.snapshot || s.updates.length ? '' : s.seed });
		}
		if (path.endsWith('/updates')) {
			s.updates.push({ seq: ++s.seq, update: body.update });
			return send(200, { seq: s.seq, waiting: s.updates.filter((u) => u.seq > s.uptoSeq).length });
		}
		if (path.endsWith('/text')) {
			s.texts.push({ text: body.text, user_id: body.user_id, converted: body.converted === true });
			return send(204);
		}
		if (path.endsWith('/snapshot')) {
			if (body.upto_seq >= s.uptoSeq) {
				s.snapshot = body.state;
				s.uptoSeq = body.upto_seq;
				s.updates = s.updates.filter((u) => u.seq > body.upto_seq);
			}
			return send(204);
		}
		return send(404, {});
	});
	s.start = () => new Promise((r) => s.server.listen(0, '127.0.0.1', () => r((s.url = 'http://127.0.0.1:' + s.server.address().port))));
	s.stop = () => new Promise((r) => (s.server.closeAllConnections?.(), s.server.close(r)));
	s.token = (user, { edit = true, page = PAGE, name = user } = {}) => {
		const t = 'tok-' + user + '-' + Math.random().toString(36).slice(2);
		s.tokens.set(t, { user_id: user, name, can_edit: edit, page });
		return t;
	};
	// what a restarted server would read back
	s.load = () => {
		const doc = new Y.Doc();
		if (s.snapshot) Y.applyUpdate(doc, Buffer.from(s.snapshot, 'base64'));
		for (const u of s.updates) Y.applyUpdate(doc, Buffer.from(u.update, 'base64'));
		return doc;
	};
	return s;
}

// An editor: a Yjs document connected to the collaboration server, as the browser's provider does.
export function editor(url, token, { page = PAGE, format = String(EDITOR_VERSION) } = {}) {
	const doc = new Y.Doc();
	const ws = new HocuspocusProviderWebsocket({ url: format ? url + '?format=' + format : url, WebSocketPolyfill: WebSocket, autoConnect: true });
	const state = { synced: false, failed: null, closed: null };
	const provider = new HocuspocusProvider({
		websocketProvider: ws,
		name: 'page:' + page,
		document: doc,
		token,
		onSynced: () => (state.synced = true),
		onAuthenticationFailed: ({ reason }) => (state.failed = reason ?? 'failed'),
		onClose: (e) => (state.closed = e?.event?.reason || e?.event?.code || true)
	});
	provider.attach(); // a provider given its own socket must be attached to it
	return {
		doc,
		provider,
		state,
		text: () => doc.getText('t').toString(),
		// a line of the page, the way the editor writes one
		line: (s) => {
			const p = new Y.XmlElement('paragraph');
			p.insert(0, [new Y.XmlText(s)]);
			doc.getXmlFragment('default').insert(doc.getXmlFragment('default').length, [p]);
		},
		type: (s) => doc.getText('t').insert(doc.getText('t').length, s),
		destroy: () => {
			provider.destroy();
			ws.destroy();
		}
	};
}
