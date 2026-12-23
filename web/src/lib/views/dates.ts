// Calendar days as 'YYYY-MM-DD' text, the way the API sends them. All arithmetic is in UTC, so a day never
// slips because of the time zone or a daylight-saving change.
const DAY = 86_400_000;

const toUtc = (key: string) => {
	const [y, m, d] = key.split('-').map(Number);
	return Date.UTC(y, m - 1, d);
};
const fromUtc = (ms: number) => new Date(ms).toISOString().slice(0, 10);

export const addDays = (key: string, n: number) => fromUtc(toUtc(key) + n * DAY);
export const daysBetween = (from: string, to: string) => Math.round((toUtc(to) - toUtc(from)) / DAY);

/** Monday of the week the day falls in. */
export function startOfWeek(key: string): string {
	const dow = (new Date(toUtc(key)).getUTCDay() + 6) % 7; // Monday = 0
	return addDays(key, -dow);
}

export const monthOf = (key: string) => key.slice(0, 7);

/** The first day of the month `delta` months from the month of `key`. */
export function addMonths(key: string, delta: number): string {
	const [y, m] = key.split('-').map(Number);
	const t = y * 12 + (m - 1) + delta;
	return `${Math.floor(t / 12)}-${String((t % 12) + 1).padStart(2, '0')}-01`;
}

/** The weeks that show a month, Monday first, each with seven days; days outside the month are included. */
export function monthGrid(key: string): string[][] {
	const first = `${monthOf(key)}-01`;
	const last = addDays(addMonths(first, 1), -1);
	const weeks: string[][] = [];
	for (let w = startOfWeek(first); w <= last; w = addDays(w, 7)) {
		weeks.push(Array.from({ length: 7 }, (_, i) => addDays(w, i)));
	}
	return weeks;
}

/** The day a work item sits on in a calendar: when it is due, else when it starts. */
export const calendarDay = (i: { due_date: string | null; start_date: string | null }) => i.due_date ?? i.start_date;

/** First and last day of an item on a timeline, or null when it has no date at all. One date means one day. */
export function span(i: { due_date: string | null; start_date: string | null }): { from: string; to: string } | null {
	const from = i.start_date ?? i.due_date;
	const to = i.due_date ?? i.start_date;
	return from && to ? { from, to } : null;
}

/** Where a bar goes in a window of `days` days starting at `windowStart`, as percentages; null when it is outside. */
export function barPlace(s: { from: string; to: string }, windowStart: string, days: number): { left: number; width: number; clippedStart: boolean; clippedEnd: boolean } | null {
	const a = daysBetween(windowStart, s.from);
	const b = daysBetween(windowStart, s.to);
	if (b < 0 || a >= days) return null;
	const from = Math.max(a, 0);
	const to = Math.min(b, days - 1);
	return { left: (from / days) * 100, width: ((to - from + 1) / days) * 100, clippedStart: a < 0, clippedEnd: b > days - 1 };
}
