// The favorites a person arranged: folders, and the things in them. The sidebar shows the folders first, then what
// sits at the top level; dropping moves a thing before another, into a folder, or a folder before another folder.
export type Thing = { kind: string; id: string; folder_id: string | null; position: number };
export type Folder = { id: string; name: string; position: number };
export type Layout = { folders: string[]; items: { kind: string; id: string; folder_id: string | null }[] };

export const keyOf = (t: { kind: string; id: string }) => `${t.kind}:${t.id}`;

// What the sidebar shows: the folders in order, each with its things, then the loose things.
export function arrangeFavorites<T extends Thing>(items: T[], folders: Folder[]) {
	const byPlace = (a: T, b: T) => a.position - b.position;
	const known = new Set(folders.map((f) => f.id));
	const sortedFolders = [...folders].sort((a, b) => a.position - b.position);
	return {
		folders: sortedFolders.map((f) => ({ ...f, items: items.filter((i) => i.folder_id === f.id).sort(byPlace) })),
		loose: items.filter((i) => !i.folder_id || !known.has(i.folder_id)).sort(byPlace)
	};
}

// The whole layout, flattened to what the server stores: the folders' ids in order and every thing with its folder, in order.
export function layoutOf<T extends Thing>(items: T[], folders: Folder[]): Layout {
	const a = arrangeFavorites(items, folders);
	return {
		folders: a.folders.map((f) => f.id),
		items: [...a.folders.flatMap((f) => f.items.map((i) => ({ kind: i.kind, id: i.id, folder_id: f.id }))), ...a.loose.map((i) => ({ kind: i.kind, id: i.id, folder_id: null }))]
	};
}

// Where a dragged thing lands: before another thing (in that thing's folder), at the end of a folder, or at the end of the top level.
export type Drop = { before: { kind: string; id: string } } | { into: string | null };

export function moveThing(layout: Layout, dragged: { kind: string; id: string }, drop: Drop): Layout {
	const k = keyOf(dragged);
	const moving = layout.items.find((i) => keyOf(i) === k);
	if (!moving) return layout;
	const rest = layout.items.filter((i) => keyOf(i) !== k);
	let at = rest.length;
	let folder: string | null = null;
	if ('before' in drop) {
		const i = rest.findIndex((x) => keyOf(x) === keyOf(drop.before));
		if (i < 0) return layout;
		at = i;
		folder = rest[i].folder_id;
	} else {
		folder = drop.into;
		// the end of that container: after its last thing
		const last = rest.map((x, i) => (x.folder_id === folder ? i : -1)).filter((i) => i >= 0).pop();
		at = last === undefined ? rest.length : last + 1;
	}
	const items = [...rest.slice(0, at), { ...moving, folder_id: folder }, ...rest.slice(at)];
	return { folders: layout.folders, items };
}

// A folder dropped before another folder, or at the end.
export function moveFolder(layout: Layout, dragged: string, before: string | null): Layout {
	const rest = layout.folders.filter((f) => f !== dragged);
	if (!layout.folders.includes(dragged)) return layout;
	const i = before === null ? rest.length : rest.indexOf(before);
	if (i < 0) return layout;
	return { folders: [...rest.slice(0, i), dragged, ...rest.slice(i)], items: layout.items };
}

// A list of ids a person ordered (the projects): the ordered ones first, as they placed them, then the rest as they come.
export function orderBy<T extends { id: string }>(list: T[], ids: string[]): T[] {
	const rank = new Map(ids.map((id, i) => [id, i]));
	return list
		.map((x, i) => ({ x, i }))
		.sort((a, b) => (rank.get(a.x.id) ?? 1e9) - (rank.get(b.x.id) ?? 1e9) || a.i - b.i)
		.map((e) => e.x);
}

// Moves one id before another (or to the end) in a list of ids: the order to save after a drop.
export function moveId(ids: string[], dragged: string, before: string | null): string[] {
	const rest = ids.filter((x) => x !== dragged);
	const i = before === null ? rest.length : rest.indexOf(before);
	if (i < 0) return ids;
	return [...rest.slice(0, i), dragged, ...rest.slice(i)];
}
