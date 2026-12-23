import { client, ok } from './api';
import type { components } from './api/schema';

type Layout = components['schemas']['Layout'];

// The person's own arrangement of the sidebar in the open workspace, shared by the shell and the customize panel.
export const prefs = $state<{ slug: string; nav: Layout; home: Layout }>({ slug: '', nav: { order: [], hidden: [] }, home: { order: [], hidden: [] } });

export async function loadPreferences(slug: string) {
	prefs.slug = slug;
	try {
		const p = await ok(client.GET('/api/v2/workspaces/{ws}/preferences', { params: { path: { ws: slug } } }));
		prefs.nav = p.nav;
		prefs.home = p.home;
	} catch {
		/* the sidebar then shows its default arrangement */
	}
}

export async function saveNav(slug: string, nav: Layout) {
	const p = await ok(client.PUT('/api/v2/workspaces/{ws}/preferences', { params: { path: { ws: slug } }, body: { nav, home: prefs.home } }));
	prefs.nav = p.nav;
}

export async function saveHome(slug: string, home: Layout) {
	const p = await ok(client.PUT('/api/v2/workspaces/{ws}/preferences', { params: { path: { ws: slug } }, body: { nav: prefs.nav, home } }));
	prefs.home = p.home;
}
