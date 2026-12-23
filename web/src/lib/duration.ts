// Time a person types ("1h 30m", "90", "1.5h", "1:30") and time shown back ("1h 30m"), in minutes.

// Minutes for what was typed, or null when it is not a duration a worklog accepts (1 minute to 24 hours).
export function parseDuration(text: string): number | null {
	const s = text.trim().toLowerCase();
	if (!s) return null;
	let minutes: number | null = null;
	let m = s.match(/^(\d+):([0-5]?\d)$/); // 1:30
	if (m) minutes = Number(m[1]) * 60 + Number(m[2]);
	if (minutes === null) {
		m = s.match(/^(?:(\d+(?:[.,]\d+)?)\s*h(?:ours?|rs?)?)?\s*(?:(\d+)\s*m(?:in(?:ute)?s?)?)?$/); // 1h30m, 1.5h, 45m, 2 hours
		if (m && (m[1] || m[2])) minutes = Math.round(Number((m[1] ?? '0').replace(',', '.')) * 60 + Number(m[2] ?? 0));
	}
	if (minutes === null && /^\d+$/.test(s)) minutes = Number(s); // a bare number is minutes
	return minutes !== null && minutes >= 1 && minutes <= 1440 ? minutes : null;
}

// "1h 30m", "45m", "2h".
export function formatDuration(minutes: number): string {
	const h = Math.floor(minutes / 60);
	const r = minutes % 60;
	if (h && r) return `${h}h ${r}m`;
	return h ? `${h}h` : `${r}m`;
}
