import { client, ok } from './api';
import type { Notification } from './types';

// The open workspace's inbox, shared by the bell in the top bar and the inbox page.
export const inbox = $state<{ items: Notification[]; unread: number; loaded: boolean }>({ items: [], unread: 0, loaded: false });

export async function loadInbox(slug: string) {
	const r = await ok(client.GET('/api/v2/workspaces/{ws}/notifications', { params: { path: { ws: slug }, query: { limit: 50 } } }));
	inbox.items = r.items;
	inbox.unread = r.unread;
	inbox.loaded = true;
}

export async function markRead(slug: string, id: string) {
	await ok(client.POST('/api/v2/workspaces/{ws}/notifications/{id}/read', { params: { path: { ws: slug, id } } }));
	await loadInbox(slug);
}

export async function markAllRead(slug: string) {
	await ok(client.POST('/api/v2/workspaces/{ws}/notifications/read-all', { params: { path: { ws: slug } } }));
	await loadInbox(slug);
}
