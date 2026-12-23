import { client, ok } from './api';
import type { Project } from './types';

// The projects of the open workspace, shared by the sidebar and the palette.
export const workspace = $state<{ slug: string; projects: Project[]; loading: boolean; order: string[] }>({
	slug: '',
	projects: [],
	loading: false,
	order: []
});

export async function loadProjects(slug: string) {
	workspace.slug = slug;
	workspace.loading = true;
	try {
		workspace.projects = (await ok(client.GET('/api/v2/workspaces/{ws}/projects', { params: { path: { ws: slug } } }))).items;
	} finally {
		workspace.loading = false;
	}
}

// The person's own order of the project list; projects they never placed follow in the default order.
export async function loadProjectOrder(slug: string) {
	try {
		const r = await ok(client.GET('/api/v2/workspaces/{ws}/project-order', { params: { path: { ws: slug } } }));
		workspace.order = r.ids;
	} catch {
		/* the list then shows its default order */
	}
}

export async function saveProjectOrder(slug: string, ids: string[]): Promise<boolean> {
	const before = workspace.order;
	workspace.order = ids;
	try {
		await ok(client.PUT('/api/v2/workspaces/{ws}/project-order', { params: { path: { ws: slug } }, body: { ids } }));
		return true;
	} catch {
		workspace.order = before;
		return false;
	}
}
