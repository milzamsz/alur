import { client, ok } from '#lib/api';

// The people of the workspace the page is in, by id, loaded once per workspace. Guests are not allowed the list; for
// them it stays empty and a person shows as nobody in particular.
let slug = '';
let loading: Promise<void> | null = null;
export const members = $state<{ byId: Record<string, { name: string; email: string }> }>({ byId: {} });

export function loadMembers(ws: string): Promise<void> {
	if (ws === slug && loading) return loading;
	slug = ws;
	members.byId = {};
	loading = ok(client.GET('/api/v2/workspaces/{ws}/members', { params: { path: { ws } } }))
		.then((r) => {
			if (ws === slug) members.byId = Object.fromEntries(r.items.map((x) => [x.user_id, { name: x.name || '', email: x.email }]));
		})
		.catch(() => undefined);
	return loading;
}

export const personName = (id: string) => members.byId[id]?.name || members.byId[id]?.email || '';
