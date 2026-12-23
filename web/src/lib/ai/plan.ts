import { client, ok } from '#lib/api';
import type { components } from '#lib/api/schema';

export type Action = components['schemas']['AiAction'];

// Makes what the assistant proposed, as the person: through the same calls they could make by hand, so what they may
// not do is refused here as it is anywhere else. It answers where the new thing can be opened.
export async function applyAction(ws: string, a: Action): Promise<{ label: string; href: string }> {
	if (a.type === 'create_work_item') {
		const w = await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/work-items', { params: { path: { ws, ref: a.project ?? '' } }, body: { title: a.title ?? '', description: a.description ?? '' } }));
		return { label: w.identifier, href: `/app/${ws}/projects/${(a.project ?? '').toUpperCase()}/work-items?peek=${w.sequence}` };
	}
	if (a.type === 'create_page') {
		const p = await ok(client.POST('/api/v2/workspaces/{ws}/wiki/pages', { params: { path: { ws } }, body: { title: a.title ?? '', parent: null } }));
		if (a.content) await ok(client.PATCH('/api/v2/workspaces/{ws}/pages/{id}', { params: { path: { ws, id: p.id } }, body: { base_version: p.version, content: a.content } }));
		return { label: p.title, href: `/app/${ws}/wiki?page=${p.id}` };
	}
	const s = await ok(client.POST('/api/v2/workspaces/{ws}/stickies', { params: { path: { ws } }, body: { body: a.body ?? '', color: 'yellow' } }));
	return { label: (a.body ?? '').slice(0, 40), href: `/app/${ws}/stickies#${s.id}` };
}

// Takes back what an action made, through the call that a person would use: the item goes to the trash, the page to the
// archive, the sticky is deleted. It reads what to take back from the place the plan pointed to.
export async function undoAction(ws: string, made: { href: string }): Promise<void> {
	const item = /\/projects\/([^/]+)\/work-items\?peek=(\d+)$/.exec(made.href);
	if (item) {
		await ok(client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}', { params: { path: { ws, ref: item[1], seq: Number(item[2]) } } }));
		return;
	}
	const pg = /\/wiki\?page=([0-9a-f-]{36})$/.exec(made.href);
	if (pg) {
		await ok(client.DELETE('/api/v2/workspaces/{ws}/pages/{id}', { params: { path: { ws, id: pg[1] } } }));
		return;
	}
	const sticky = /\/stickies#([0-9a-f-]{36})$/.exec(made.href);
	if (sticky) {
		await ok(client.DELETE('/api/v2/workspaces/{ws}/stickies/{id}', { params: { path: { ws, id: sticky[1] } } }));
		return;
	}
	throw new Error('nothing to take back');
}
