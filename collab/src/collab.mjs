// The collaboration server. It holds no rules: Go says who may connect and whether they may edit, and Go stores the
// document. This process only merges what people type and tells the others.
import { timingSafeEqual } from 'node:crypto';
import { Server } from '@hocuspocus/server';
import * as Y from 'yjs';
import { GoError, goClient } from './go.mjs';
import { isLegacy, legacyText, legacyToMarkdown, readMarkdown, writeMarkdown, FORMAT, FORMAT_KEY, EDITOR_VERSION } from './schema.mjs';

// What an editor is told when the server closes its connection: the document was thrown away (start again), or access
// was taken away (stop). A server-side close carries a reason, not a numeric code, so the reason is what the editor reads.
export const RESET_REASON = 'document reset';
export const REVOKED_REASON = 'access revoked';
const OUTDATED_REASON = 'editor outdated';

const LOADING = Symbol('load'); // the origin of what is read back from storage: it is already stored

// The editor keeps its document in the fragment FIELD, as real nodes (format 2). The page's text is Markdown.
export { FIELD, FORMAT, isLegacy } from './schema.mjs';

// seedFragment writes Markdown into an empty document the way the editor would: as nodes.
export function seedFragment(doc, markdown) {
	writeMarkdown(doc, markdown);
}

// textOf reads the document back as Markdown, the page's text.
export function textOf(doc) {
	return readMarkdown(doc);
}

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
// A pause that does not keep the process alive by itself: the server's own sockets do that while it runs.
// Who is here and where their cursor is. Other people's browsers draw this, so the server decides what it says: the
// name is the one Go gave, the colour follows from the person, and the only thing taken from the sender is a small
// cursor position. Anything else a client puts in its awareness is dropped.
const COLORS = ['#e11d48', '#ea580c', '#ca8a04', '#16a34a', '#0891b2', '#2563eb', '#7c3aed', '#c026d3'];
export function colorFor(userId) {
	let h = 0;
	for (const ch of String(userId)) h = (h * 31 + ch.charCodeAt(0)) >>> 0;
	return COLORS[h % COLORS.length];
}
export function presence(state, context) {
	const out = { user: { name: String(context.name ?? '').slice(0, 80), color: colorFor(context.userId) } };
	const c = state?.cursor;
	if (c && typeof c === 'object' && !Array.isArray(c) && JSON.stringify(c).length <= 512) out.cursor = { anchor: c.anchor, head: c.head };
	return out;
}

const sleep = (ms) => new Promise((r) => setTimeout(r, ms).unref?.());

export function createCollab(options) {
	const {
		go,
		secret = '', // what Go shows to call this server's own routes (/internal/reset)
		port = 0,
		address = '127.0.0.1',
		compactAfter = 50, // updates waiting in storage before they are folded into a snapshot
		recheckMs = 30_000, // how often a connection's access is confirmed with Go
		awarenessBurst = 40, // presence updates one connection may send at once, then awarenessPerSecond after that
		awarenessPerSecond = 20,
		maxPerUser = 20, // open document connections one person may hold; a person with many tabs is fine, a loop of them is not
		retryMs = [100, 400, 1600, 5000], // pauses between the first attempts to store an update
		flushRetryMs = [500, 2000, 8000, 30_000], // then, in the background, until Go takes it (the last pause repeats)
		textRetryMs = [500, 2000, 8000, 30_000], // the same, for the page's text
		debounce = 2000,
		maxDebounce = 10_000,
		log = () => {}
	} = options;

	// Per document: what has been stored, in order. Updates are sent one at a time so Go sees them in the order they
	// happened.
	const books = new Map();
	let closed = false; // set by stop(): background retries end
	const book = (name) => {
		let b = books.get(name);
		if (!b) books.set(name, (b = { chain: Promise.resolve(), lastSeq: 0, waiting: 0, ctx: null, pending: null, flushing: null, editor: null, sentText: null, wantText: false, textDoc: null, textSyncing: null, discard: false }));
		return b;
	};

	// An update Go would not take (it was unreachable for every attempt) is kept, merged with the others, and sent in the
	// background until it is accepted: even after the last editor has left and the document is gone from memory. Yjs
	// updates can be applied again and in any order, so sending late loses nothing and duplicates nothing.
	function keep(ctx, b, update) {
		b.pending = b.pending ? Y.mergeUpdates([b.pending, update]) : update;
		if (b.flushing) return;
		b.flushing = (async () => {
			for (let i = 0; b.pending && !closed; i++) {
				await sleep(flushRetryMs[Math.min(i, flushRetryMs.length - 1)]);
				if (closed) break;
				if (await flushPending(ctx, b)) i = -1;
			}
			b.flushing = null;
		})();
	}

	async function flushPending(ctx, b) {
		const update = b.pending;
		if (!update) return true;
		b.pending = null;
		try {
			const r = await go.append(ctx.workspaceId, ctx.pageId, update);
			b.lastSeq = Math.max(b.lastSeq, r.seq);
			b.waiting = r.waiting;
			return true;
		} catch (e) {
			if (e instanceof GoError && e.status >= 400 && e.status < 500) {
				log('update refused', e.status); // refused again and again: let go of it
				return true;
			}
			b.pending = b.pending ? Y.mergeUpdates([update, b.pending]) : update;
			return false;
		}
	}

	function enqueue(name, ctx, update) {
		const b = book(name);
		if (b.discard) return b.chain; // the document was thrown away: what is left of it is not stored
		b.chain = b.chain.then(async () => {
			for (let attempt = 0; ; attempt++) {
				try {
					const r = await go.append(ctx.workspaceId, ctx.pageId, update);
					b.lastSeq = Math.max(b.lastSeq, r.seq);
					b.waiting = r.waiting;
					return;
				} catch (e) {
					if (e instanceof GoError && e.status >= 400 && e.status < 500) {
						log('update refused', e.status); // a refusal is not retried: it would be refused again
						return;
					}
					if (attempt >= retryMs.length) return keep(ctx, b, update);
					await sleep(retryMs[attempt]);
				}
			}
		});
		return b.chain;
	}

	// The page's text follows the live document: after each store (a few seconds after typing stops, and when the last
	// editor leaves) the text is sent to Go, on behalf of the person who last changed it, and retried in the background
	// until Go takes it. Only the latest text matters, so a retry sends what the document says then.
	function syncText(b, document) {
		if (b.discard || !b.ctx || !b.editor) return;
		b.textDoc = document;
		b.wantText = true;
		if (b.textSyncing) return;
		b.textSyncing = (async () => {
			for (let i = 0; b.wantText && !b.discard && !closed; ) {
				b.wantText = false;
				const text = textOf(b.textDoc);
				if (text === b.sentText) continue;
				try {
					const converted = b.converted === true;
					await go.text(b.ctx.workspaceId, b.ctx.pageId, text, b.editor, converted);
					if (converted) b.converted = false; // Go has kept the old text in the history: only the first text says so
					b.sentText = text;
					i = 0;
				} catch (e) {
					if (e instanceof GoError && e.status >= 400 && e.status < 500) {
						log('text refused', e.status);
						continue; // refused again and again: let go of it
					}
					b.wantText = true;
					await sleep(textRetryMs[Math.min(i++, textRetryMs.length - 1)]);
				}
			}
			b.textSyncing = null;
		})();
	}

	async function compact(name, ctx, document) {
		const b = book(name);
		await b.chain; // everything the document holds is stored, or marked dirty, before the snapshot
		if (b.waiting === 0) return;
		const state = Y.encodeStateAsUpdate(document);
		try {
			await go.snapshot(ctx.workspaceId, ctx.pageId, state, b.lastSeq);
			b.waiting = 0;
		} catch (e) {
			log('snapshot failed', e.message);
		}
	}

	// A token bucket per connection for presence updates.
	const buckets = new WeakMap();
	function allow(connection) {
		const now = Date.now();
		let b = buckets.get(connection);
		if (!b) buckets.set(connection, (b = { tokens: awarenessBurst, at: now }));
		b.tokens = Math.min(awarenessBurst, b.tokens + ((now - b.at) / 1000) * awarenessPerSecond);
		b.at = now;
		if (b.tokens < 1) return false;
		b.tokens -= 1;
		return true;
	}

	const server = new Server({
		port,
		address,
		stopOnSignals: false,
		debounce,
		maxDebounce,
		websocketOptions: { maxPayload: 2 * 1024 * 1024 },
		quiet: true,

		async onAuthenticate({ token, documentName, connectionConfig, requestParameters }) {
			// An editor that still writes a paragraph for each line of Markdown must not touch a document made of nodes: it says which
			// format it speaks, and only the current one is let in. A tab opened before an update shows its owner that it has to reload.
			if (requestParameters?.get?.('format') !== String(EDITOR_VERSION)) {
				// Hocuspocus reads reason when reporting authentication failures to the client.
				throw Object.assign(new Error(OUTDATED_REASON), { reason: OUTDATED_REASON });
			}
			if (!documentName.startsWith('page:') || !UUID.test(documentName.slice(5))) throw new Error('not a document of this server');
			let who;
			try {
				who = await go.authenticate(token, documentName);
			} catch (e) {
				throw new Error(e instanceof GoError && e.status === 403 ? 'not allowed' : 'cannot check access right now');
			}
			// Counted from what is open now, so a connection that never completed cannot leave a count behind. Two that
			// arrive in the same instant may both pass: the limit is a brake, not an exact count.
			let open = 0;
			for (const doc of server.hocuspocus.documents.values()) for (const c of doc.connections.keys()) if (c.context?.userId === who.user_id) open++;
			if (open >= maxPerUser) throw new Error('too many connections');
			connectionConfig.readOnly = !who.can_edit; // a viewer receives the document and cannot change it
			return { userId: who.user_id, name: who.name, workspaceId: who.workspace_id, pageId: who.page_id, canEdit: who.can_edit };
		},

		async beforeHandleAwareness({ states, context, connection }) {
			if (!context?.userId) return;
			// A cursor moves many times a second; a loop could send thousands. Over the allowance an update is dropped
			// (the next one carries the position anyway), and nothing is sent on to the others.
			if (connection && !allow(connection)) return void states.clear();
			for (const [id, st] of states) if (st) states.set(id, presence(st, context));
		},

		async onLoadDocument({ document, documentName, context }) {
			const st = await go.state(context.workspaceId, context.pageId);
			const b = book(documentName);
			b.ctx = { workspaceId: context.workspaceId, pageId: context.pageId }; // where this document lives, for the store hook
			b.editor = b.editor ?? context.userId; // who the text is credited to until someone changes it
			b.discard = false;
			b.lastSeq = st.upto_seq;
			b.waiting = st.updates.length;
			document.transact(() => {
				if (st.snapshot) Y.applyUpdate(document, Buffer.from(st.snapshot, 'base64'));
				for (const u of st.updates) {
					Y.applyUpdate(document, Buffer.from(u.update, 'base64'));
					b.lastSeq = Math.max(b.lastSeq, u.seq);
				}
			}, LOADING);
			// A page nobody has edited live starts from its text. The seed is stored at once: the editors that join
			// will refer to its parts, so it must come back the same every time.
			if (!st.snapshot && st.updates.length === 0) {
				// written with the origin of a load: the whole state is stored just below, once, not again as a change
				if (st.seed) document.transact(() => seedFragment(document, legacyToMarkdown(st.seed)), LOADING);
				else document.transact(() => document.getMap('meta').set(FORMAT_KEY, FORMAT), LOADING);
				await enqueue(documentName, context, Y.encodeStateAsUpdate(document));
			} else if (isLegacy(document)) {
				// A document made before nodes: each paragraph held a line of Markdown. It is turned into nodes once, here, before
				// anyone joins, and the change is stored like any other, so every editor starts from the same nodes.
				const before = Y.encodeStateVector(document);
				document.transact(() => writeMarkdown(document, legacyToMarkdown(legacyText(document))), LOADING);
				await enqueue(documentName, context, Y.encodeStateAsUpdate(document, before));
				b.converted = true;
				syncText(b, document); // the page's text is the converted one at once, and Go keeps the old text in the history
			}
			return document;
		},

		async onChange({ documentName, update, context, transactionOrigin }) {
			if (transactionOrigin === LOADING || !context) return;
			const b = book(documentName);
			if (context.userId) b.editor = context.userId;
			await enqueue(documentName, context, update);
		},

		async onStoreDocument({ documentName, document }) {
			const b = books.get(documentName);
			if (!b?.ctx || b.discard) return;
			if (b.waiting >= compactAfter) await compact(documentName, b.ctx, document);
			syncText(b, document);
		},

		// Go's calls to this server, and the health check. Anything else gets Hocuspocus's own welcome.
		async onRequest({ request, response }) {
			const path = new URL(request.url ?? '/', 'http://x').pathname;
			const say = (code, body) => {
				response.writeHead(code, { 'Content-Type': 'application/json' });
				response.end(JSON.stringify(body));
				throw null; // the request is answered: stop here
			};
			if (path === '/healthz') say(200, { ok: true });
			if (path !== '/internal/reset') return;
			const given = Buffer.from((request.headers.authorization ?? '').replace(/^Bearer /, ''));
			const want = Buffer.from(secret);
			if (request.method !== 'POST' || !secret || given.length !== want.length || !timingSafeEqual(given, want)) say(404, { error: 'not found' });
			const chunks = [];
			for await (const c of request) chunks.push(c);
			let name = '';
			try {
				name = JSON.parse(Buffer.concat(chunks).toString()).document ?? '';
			} catch {
				say(400, { error: 'bad body' });
			}
			if (!name.startsWith('page:') || !UUID.test(name.slice(5))) say(400, { error: 'not a document of this server' });
			discard(name);
			say(200, { ok: true });
		},

		async afterUnloadDocument({ documentName }) {
			books.delete(documentName);
		}
	});

	// A document whose text was changed another way is thrown away: nothing more of it is stored or sent, and its editors
	// are sent away to reconnect, to a document that starts again from the page's text.
	function discard(name) {
		const b = books.get(name);
		if (b) {
			b.discard = true;
			b.pending = null;
			b.wantText = false;
		}
		// Closed with a code of its own: an editor that was sent away must drop the document it holds and start again, not
		// reconnect and merge the old text with the new.
		for (const connection of [...(server.hocuspocus.documents.get(name)?.connections.keys() ?? [])]) connection.close({ code: 1000, reason: RESET_REASON });
	}

	// A connection that has lost access is closed, and one that has lost the right to edit becomes read-only.
	let timer;
	async function recheck() {
		const asked = new Map();
		for (const doc of server.hocuspocus.documents.values()) {
			for (const connection of [...doc.connections.keys()]) {
				const c = connection.context;
				if (!c?.userId) continue;
				const key = c.userId + '|' + c.pageId;
				if (!asked.has(key)) asked.set(key, go.recheck(c.userId, c.workspaceId, c.pageId).catch(() => null));
				const verdict = await asked.get(key);
				if (!verdict) continue; // Go could not be reached: keep what is open, ask again next time
				if (!verdict.can_view) connection.close({ code: 1000, reason: REVOKED_REASON });
				else if (!verdict.can_edit && !connection.readOnly) connection.readOnly = true;
			}
		}
	}

	return {
		server,
		recheck,
		async start() {
			await server.listen(port);
			if (recheckMs > 0) timer = setInterval(() => recheck().catch((e) => log('recheck failed', e.message)), recheckMs);
			return server.address;
		},
		async stop() {
			clearInterval(timer);
			server.hocuspocus.flushPendingStores();
			await Promise.all([...books.values()].map((b) => b.chain));
			// One last try for anything Go has not taken yet, before this process goes (the text is given a few seconds).
			await Promise.all([...books.values()].filter((b) => b.pending && b.ctx).map((b) => flushPending(b.ctx, b)));
			await Promise.race([Promise.all([...books.values()].map((b) => b.textSyncing)), sleep(3000)]);
			closed = true; // whatever is still being retried is let go: this process is ending
			await server.destroy();
		},
		books
	};
}

export { goClient };
