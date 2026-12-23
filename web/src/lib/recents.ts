import { client } from './api';

// Tells the server that the person opened something, so Home can offer to go back to it. A failure is not worth
// bothering anyone about, and opening the same thing again within half a minute says nothing new.
const lastSent = new Map<string, number>();

export function visit(slug: string, kind: 'work_item' | 'page' | 'project', id: string) {
	const key = `${slug}:${kind}:${id}`;
	const now = Date.now();
	if (now - (lastSent.get(key) ?? 0) < 30_000) return;
	lastSent.set(key, now);
	client.POST('/api/v2/workspaces/{ws}/recents', { params: { path: { ws: slug } }, body: { kind, id } }).catch(() => {});
}
