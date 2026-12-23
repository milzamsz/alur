import { client, ok } from '#lib/api';
import { layoutOf, type Layout } from '#lib/favorites-model';
import type { components } from '#lib/api/schema';

export type Favorite = components['schemas']['Favorite'];
export type FavoriteFolder = components['schemas']['FavoriteFolder'];
type Kind = Favorite['kind'];

// What the person starred in the workspace they are in: the sidebar lists it and the star buttons read it.
export const favorites = $state<{ items: Favorite[]; folders: FavoriteFolder[]; slug: string }>({ items: [], folders: [], slug: '' });

export async function loadFavorites(slug: string) {
	try {
		const r = await ok(client.GET('/api/v2/workspaces/{ws}/favorites', { params: { path: { ws: slug } } }));
		if (favorites.slug !== slug) favorites.slug = slug;
		favorites.items = r.items;
		favorites.folders = r.folders;
	} catch {
		// the next page load tries again; a missing list is not worth an error
	}
}

export const isFavorite = (kind: Kind, id: string) => favorites.items.some((f) => f.kind === kind && f.id === id);

// Stars or unstars at once and puts it right when the server says no.
export async function toggleFavorite(slug: string, kind: Kind, id: string): Promise<boolean> {
	const was = isFavorite(kind, id);
	const params = { params: { path: { ws: slug, kind, id } } };
	try {
		await ok(was ? client.DELETE('/api/v2/workspaces/{ws}/favorites/{kind}/{id}', params) : client.PUT('/api/v2/workspaces/{ws}/favorites/{kind}/{id}', params));
		await loadFavorites(slug);
		return true;
	} catch {
		return false;
	}
}

// A new folder goes first; the sidebar opens it for a name.
export async function createFolder(slug: string, name: string): Promise<boolean> {
	try {
		await ok(client.POST('/api/v2/workspaces/{ws}/favorites/folders', { params: { path: { ws: slug } }, body: { name } }));
		await loadFavorites(slug);
		return true;
	} catch {
		return false;
	}
}

export async function renameFolder(slug: string, id: string, name: string): Promise<boolean> {
	try {
		await ok(client.PATCH('/api/v2/workspaces/{ws}/favorites/folders/{id}', { params: { path: { ws: slug, id } }, body: { name } }));
		await loadFavorites(slug);
		return true;
	} catch {
		return false;
	}
}

// What was in the folder stays in the favorites, at the top level.
export async function deleteFolder(slug: string, id: string): Promise<boolean> {
	try {
		await ok(client.DELETE('/api/v2/workspaces/{ws}/favorites/folders/{id}', { params: { path: { ws: slug, id } } }));
		await loadFavorites(slug);
		return true;
	} catch {
		return false;
	}
}

export const currentLayout = (): Layout => layoutOf(favorites.items, favorites.folders);

// Shows a new arrangement at once and puts it right when the server says no.
export async function saveLayout(slug: string, layout: Layout): Promise<boolean> {
	const before = { items: favorites.items, folders: favorites.folders };
	const place = new Map(layout.items.map((x, i) => [`${x.kind}:${x.id}`, { folder_id: x.folder_id, position: i }]));
	favorites.items = favorites.items.map((f) => ({ ...f, ...(place.get(`${f.kind}:${f.id}`) ?? {}) }));
	favorites.folders = favorites.folders.map((f) => ({ ...f, position: Math.max(0, layout.folders.indexOf(f.id)) }));
	try {
		await ok(client.PUT('/api/v2/workspaces/{ws}/favorites/order', { params: { path: { ws: slug } }, body: layout as { folders: string[]; items: { kind: Kind; id: string; folder_id: string | null }[] } }));
		return true;
	} catch {
		favorites.items = before.items;
		favorites.folders = before.folders;
		return false;
	}
}
