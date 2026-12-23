import type { WorkItem } from '#lib/types';

// The filters the work item list understands: the same names the API accepts for a saved view.
export const filterKeys = ['state', 'priority', 'cycle', 'assignee', 'q'] as const;
export type FilterKey = (typeof filterKeys)[number];
export type Filters = Partial<Record<FilterKey, string>>;

export function readFilters(q: { get(name: string): string | null }): Filters {
	const f: Filters = {};
	for (const k of filterKeys) {
		const v = q.get(k);
		if (v) f[k] = v;
	}
	return f;
}

// matches says whether an item passes every filter. `me` is the signed-in person's id.
export function matches(item: WorkItem, f: Filters, me: string): boolean {
	if (f.state && item.state_id !== f.state) return false;
	if (f.priority && item.priority !== f.priority) return false;
	if (f.cycle && item.cycle_id !== f.cycle) return false;
	if (f.assignee && !item.assignee_ids.includes(f.assignee === 'me' ? me : f.assignee)) return false;
	if (f.q) {
		const needle = f.q.toLowerCase();
		if (!item.title.toLowerCase().includes(needle) && !item.identifier.toLowerCase().includes(needle)) return false;
	}
	return true;
}

export function sameFilters(a: Filters, b: Filters): boolean {
	return filterKeys.every((k) => (a[k] ?? '') === (b[k] ?? ''));
}
