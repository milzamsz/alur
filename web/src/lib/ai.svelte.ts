import { client, ok } from '#lib/api';

// Whether the assistant is on for the workspace the page is in. It is off until the server has a model key, and
// then every place that offers it stays out of the way.
export const ai = $state({ enabled: false, ready: false, agents: true, memory: true });
let loaded = '';

export function loadAi(ws: string, force = false) {
	if (loaded === ws && !force) return;
	loaded = ws;
	ai.enabled = false;
	ai.ready = false;
	ok(client.GET('/api/v2/workspaces/{ws}/ai/status', { params: { path: { ws } } }))
		.then((r) => {
			if (loaded !== ws) return;
			ai.enabled = r.enabled;
			ai.agents = r.agents;
			ai.memory = r.memory;
			ai.ready = true;
		})
		.catch(() => {
			if (loaded === ws) ai.ready = true;
		});
}

// The conversation open in the assistant panel. It outlives the panel, so closing and reopening it picks up where it was.
export const assistant = $state<{ thread: string | null }>({ thread: null });

// The person's recent conversations, for the list beside the chat. Chat reloads them after every answer.
export const threads = $state<{ items: { id: string; title: string; updated_at: string }[] }>({ items: [] });

export async function loadThreads(ws: string) {
	try {
		threads.items = (await ok(client.GET('/api/v2/workspaces/{ws}/ai/threads', { params: { path: { ws } } }))).items;
	} catch {
		threads.items = [];
	}
}
