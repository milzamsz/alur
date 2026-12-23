// The client of the Go server's internal collaboration API. It shows the shared secret and nothing else.

export class GoError extends Error {
	constructor(status, body) {
		super('go answered ' + status);
		this.status = status;
		this.body = body;
	}
}

export function goClient({ url, secret, fetchImpl = fetch, timeoutMs = 10_000 }) {
	async function call(method, path, body) {
		const res = await fetchImpl(url.replace(/\/$/, '') + '/internal/collab' + path, {
			method,
			headers: { Authorization: 'Bearer ' + secret, ...(body ? { 'Content-Type': 'application/json' } : {}) },
			body: body ? JSON.stringify(body) : undefined,
			signal: AbortSignal.timeout(timeoutMs)
		});
		if (res.status === 204) return null;
		const text = await res.text();
		let json = null;
		try {
			json = text ? JSON.parse(text) : null;
		} catch {
			/* not JSON: the status says enough */
		}
		if (!res.ok) throw new GoError(res.status, json);
		return json;
	}
	const page = (ws, id) => '/workspaces/' + ws + '/pages/' + id;
	return {
		authenticate: (token, document) => call('POST', '/authenticate', { token, document }),
		recheck: (userId, workspaceId, pageId) => call('POST', '/recheck', { user_id: userId, workspace_id: workspaceId, page_id: pageId }),
		state: (ws, id) => call('GET', page(ws, id) + '/state'),
		append: (ws, id, update) => call('POST', page(ws, id) + '/updates', { update: Buffer.from(update).toString('base64') }),
		text: (ws, id, text, userId, converted = false) => call('POST', page(ws, id) + '/text', { text, user_id: userId, ...(converted ? { converted: true } : {}) }),
		snapshot: (ws, id, state, uptoSeq) => call('POST', page(ws, id) + '/snapshot', { state: Buffer.from(state).toString('base64'), upto_seq: uptoSeq })
	};
}
