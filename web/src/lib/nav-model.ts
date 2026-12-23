// The sidebar's items are named by keys; a person's arrangement is an order and a list of hidden keys. This turns the
// default list and that arrangement into what is shown and what waits under "More".
export type NavKey = 'home' | 'inbox' | 'drafts' | 'my-work' | 'stickies' | 'ask' | 'projects' | 'views' | 'analytics' | 'dashboards' | 'cycles' | 'initiatives' | 'teamspaces' | 'customers' | 'updates' | 'members' | 'contribution';

// Every key, in its default order, and the section it belongs to. A key stays in its section.
export const defaults: { key: NavKey; section: 'main' | 'workspace' }[] = [
	{ key: 'home', section: 'main' },
	{ key: 'inbox', section: 'main' },
	{ key: 'drafts', section: 'main' },
	{ key: 'my-work', section: 'main' },
	{ key: 'stickies', section: 'main' },
	{ key: 'ask', section: 'main' },
	{ key: 'projects', section: 'workspace' },
	{ key: 'views', section: 'workspace' },
	{ key: 'analytics', section: 'workspace' },
	{ key: 'dashboards', section: 'workspace' },
	{ key: 'cycles', section: 'workspace' },
	{ key: 'initiatives', section: 'workspace' },
	{ key: 'teamspaces', section: 'workspace' },
	{ key: 'customers', section: 'workspace' },
	{ key: 'updates', section: 'workspace' },
	{ key: 'members', section: 'workspace' },
	{ key: 'contribution', section: 'workspace' }
];

// Home cannot be hidden: it is the way back.
const pinned = new Set<NavKey>(['home']);

// What a person who never arranged the sidebar sees: the places they use most, with the rest under "More". Members and
// Contribution are settings pages and are reachable from Settings and the command palette. Once anyone saves an
// arrangement it is theirs, and this list no longer applies.
const startHidden: NavKey[] = ['dashboards', 'customers', 'updates', 'members', 'contribution'];

// The order and the hidden keys that apply: the person's own, or the start for someone who has not arranged anything.
export function effective(order: string[], hidden: string[]): { order: string[]; hidden: string[] } {
	return order.length === 0 && hidden.length === 0 ? { order: [], hidden: [...startHidden] } : { order, hidden };
}

export function arrange(section: 'main' | 'workspace', order0: string[], hidden0: string[]): { shown: NavKey[]; more: NavKey[] } {
	const { order, hidden } = effective(order0, hidden0);
	const keys = defaults.filter((d) => d.section === section).map((d) => d.key);
	const rank = (k: NavKey) => {
		const i = order.indexOf(k);
		return i < 0 ? 1000 + keys.indexOf(k) : i; // a key the person never placed keeps its default place, after the placed ones
	};
	const sorted = [...keys].sort((a, b) => rank(a) - rank(b));
	return {
		shown: sorted.filter((k) => pinned.has(k) || !hidden.includes(k)),
		more: sorted.filter((k) => !pinned.has(k) && hidden.includes(k))
	};
}

export const canHide = (k: NavKey) => !pinned.has(k);

// The order to save: both sections' keys, as arranged, so a reload shows the same thing.
export function orderOf(order: string[], hidden: string[]): string[] {
	return (['main', 'workspace'] as const).flatMap((s) => {
		const a = arrange(s, order, hidden);
		return [...a.shown, ...a.more];
	});
}

export function move(order: string[], hidden: string[], key: NavKey, by: -1 | 1): string[] {
	const section = defaults.find((d) => d.key === key)!.section;
	const a = arrange(section, order, hidden);
	const list = [...a.shown, ...a.more];
	const i = list.indexOf(key);
	const j = i + by;
	if (i < 0 || j < 0 || j >= list.length) return orderOf(order, hidden);
	[list[i], list[j]] = [list[j], list[i]];
	const other = (section === 'main' ? 'workspace' : 'main') as 'main' | 'workspace';
	const rest = (() => {
		const b = arrange(other, order, hidden);
		return [...b.shown, ...b.more];
	})();
	return section === 'main' ? [...list, ...rest] : [...rest, ...list];
}

// The same idea for any list of keys that a person can order and hide (the widgets of Home). Keys not placed keep
// their default place after the placed ones; unknown keys are ignored; pinned keys cannot be hidden.
export function arrangeKeys<T extends string>(keys: readonly T[], order: string[], hidden: string[], pinned: readonly T[] = []): { shown: T[]; more: T[] } {
	const rank = (k: T) => {
		const i = order.indexOf(k);
		return i < 0 ? 1000 + keys.indexOf(k) : i;
	};
	const sorted = [...keys].sort((a, b) => rank(a) - rank(b));
	return { shown: sorted.filter((k) => pinned.includes(k) || !hidden.includes(k)), more: sorted.filter((k) => !pinned.includes(k) && hidden.includes(k)) };
}

// One place up or down among all the keys (shown and hidden), as a full order to save.
export function moveKey<T extends string>(keys: readonly T[], order: string[], hidden: string[], key: T, by: -1 | 1, pinned: readonly T[] = []): T[] {
	const a = arrangeKeys(keys, order, hidden, pinned);
	const list = [...a.shown, ...a.more];
	const i = list.indexOf(key);
	const j = i + by;
	if (i < 0 || j < 0 || j >= list.length) return list;
	[list[i], list[j]] = [list[j], list[i]];
	return list;
}
