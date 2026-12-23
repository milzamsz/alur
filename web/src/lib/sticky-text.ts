// A sticky's text is plain text with a little markup: **bold**, _italic_ and "- [ ] task" / "- [x] task" lines.
// The server never reads it; this is how the web app shows it and ticks a task without opening the note.

export type Span = { text: string; bold?: boolean; italic?: boolean };

// **bold** anywhere; _italic_ only when the underscores stand at the edge of a word, so snake_case stays plain.
const inline = /\*\*([^*\n]+)\*\*|(?<![A-Za-z0-9])_([^_\n]+)_(?![A-Za-z0-9])/g;

export function spans(text: string): Span[] {
	const out: Span[] = [];
	let at = 0;
	for (const hit of text.matchAll(inline)) {
		const start = hit.index ?? 0;
		if (start > at) out.push({ text: text.slice(at, start) });
		out.push(hit[1] !== undefined ? { text: hit[1], bold: true } : { text: hit[2], italic: true });
		at = start + hit[0].length;
	}
	if (at < text.length) out.push({ text: text.slice(at) });
	return out;
}

export type Line = { index: number; check: boolean; checked: boolean; text: string };

const task = /^- \[( |x|X)\] ?(.*)$/;

export function lines(body: string): Line[] {
	return body.split('\n').map((raw, index) => {
		const t = task.exec(raw);
		return t ? { index, check: true, checked: t[1] !== ' ', text: t[2] } : { index, check: false, checked: false, text: raw };
	});
}

// Ticks or unticks the task on one line. Any other line is left as it is.
export function toggle(body: string, index: number): string {
	const all = body.split('\n');
	const t = task.exec(all[index] ?? '');
	if (!t) return body;
	all[index] = `- [${t[1] === ' ' ? 'x' : ' '}] ${t[2]}`;
	return all.join('\n');
}

// Wraps the selected text (or an empty pair) in a marker: Bold is "**", italic is "_". Returns the new text and the
// selection to restore. Wrapping text that is already wrapped takes the markers off again.
export function wrap(body: string, start: number, end: number, marker: string): { body: string; start: number; end: number } {
	const m = marker.length;
	const picked = body.slice(start, end);
	if (picked.length >= 2 * m && picked.startsWith(marker) && picked.endsWith(marker)) {
		const inner = picked.slice(m, picked.length - m);
		return { body: body.slice(0, start) + inner + body.slice(end), start, end: start + inner.length };
	}
	if (start >= m && body.slice(start - m, start) === marker && body.slice(end, end + m) === marker) {
		return { body: body.slice(0, start - m) + picked + body.slice(end + m), start: start - m, end: end - m };
	}
	return { body: body.slice(0, start) + marker + picked + marker + body.slice(end), start: start + m, end: end + m };
}

// Turns the line the caret is on into a task, or back into plain text when it already is one.
export function checklist(body: string, caret: number): { body: string; caret: number } {
	const from = body.lastIndexOf('\n', caret - 1) + 1;
	const next = body.indexOf('\n', caret);
	const to = next < 0 ? body.length : next;
	const line = body.slice(from, to);
	const t = task.exec(line);
	if (t) return { body: body.slice(0, from) + t[2] + body.slice(to), caret: Math.max(from, caret - (line.length - t[2].length)) };
	return { body: body.slice(0, from) + '- [ ] ' + line + body.slice(to), caret: caret + 6 };
}
