import { client, ok } from './api';
import type { components } from './api/schema';

export type Sticky = components['schemas']['Sticky'];
export type Colour = Sticky['color'];

// The person's own stickies in the open workspace, shared by the quick panel and the Stickies page.
// `fresh` is the note just added and where (the panel, the page or Home), so only that place opens it for typing.
export type Surface = 'panel' | 'page' | 'home';
export const stickies = $state<{ items: Sticky[]; loading: boolean; fresh: string }>({ items: [], loading: false, fresh: '' });

export async function loadStickies(slug: string, q = '') {
	stickies.loading = true;
	try {
		stickies.items = (await ok(client.GET('/api/v2/workspaces/{ws}/stickies', { params: { path: { ws: slug }, query: q.trim() ? { q: q.trim() } : {} } }))).items;
	} finally {
		stickies.loading = false;
	}
}

export async function addSticky(slug: string, surface: Surface, color: Colour = 'yellow') {
	const s = await ok(client.POST('/api/v2/workspaces/{ws}/stickies', { params: { path: { ws: slug } }, body: { body: '', color } }));
	stickies.items = [s, ...stickies.items];
	stickies.fresh = `${surface}:${s.id}`; // the new card opens ready to type
	return s;
}

export async function saveSticky(slug: string, id: string, changes: { body?: string; color?: Colour }) {
	const s = await ok(client.PATCH('/api/v2/workspaces/{ws}/stickies/{id}', { params: { path: { ws: slug, id } }, body: changes }));
	stickies.items = stickies.items.map((x) => (x.id === id ? s : x));
}

export async function removeSticky(slug: string, id: string) {
	await ok(client.DELETE('/api/v2/workspaces/{ws}/stickies/{id}', { params: { path: { ws: slug, id } } }));
	stickies.items = stickies.items.filter((x) => x.id !== id);
}

// Colours of the notes. Each keeps its text readable on its own background in both themes.
export const palette: Record<Colour, { card: string; swatch: string }> = {
	yellow: { card: 'bg-yellow-100 text-yellow-950 dark:bg-yellow-900/60 dark:text-yellow-50', swatch: 'bg-yellow-300' },
	orange: { card: 'bg-orange-100 text-orange-950 dark:bg-orange-900/60 dark:text-orange-50', swatch: 'bg-orange-400' },
	red: { card: 'bg-red-100 text-red-950 dark:bg-red-900/60 dark:text-red-50', swatch: 'bg-red-400' },
	pink: { card: 'bg-pink-100 text-pink-950 dark:bg-pink-900/60 dark:text-pink-50', swatch: 'bg-pink-400' },
	purple: { card: 'bg-purple-100 text-purple-950 dark:bg-purple-900/60 dark:text-purple-50', swatch: 'bg-purple-400' },
	blue: { card: 'bg-blue-100 text-blue-950 dark:bg-blue-900/60 dark:text-blue-50', swatch: 'bg-blue-400' },
	teal: { card: 'bg-teal-100 text-teal-950 dark:bg-teal-900/60 dark:text-teal-50', swatch: 'bg-teal-400' },
	green: { card: 'bg-green-100 text-green-950 dark:bg-green-900/60 dark:text-green-50', swatch: 'bg-green-400' },
	gray: { card: 'bg-zinc-200 text-zinc-950 dark:bg-zinc-700/70 dark:text-zinc-50', swatch: 'bg-zinc-400' }
};
export const colours = Object.keys(palette) as Colour[];
