// An @mention is "@" followed by a person's e-mail address: the same rule as the server (internal/notify).
const mention = /@([A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,})/g;

export type Piece = { text: string; mention: boolean };

// Splits a comment into plain text and mentions, in order, so the page can show a mention differently.
export function pieces(body: string): Piece[] {
	const out: Piece[] = [];
	let at = 0;
	for (const hit of body.matchAll(mention)) {
		const start = hit.index ?? 0;
		if (start > at) out.push({ text: body.slice(at, start), mention: false });
		out.push({ text: hit[0], mention: true });
		at = start + hit[0].length;
	}
	if (at < body.length) out.push({ text: body.slice(at), mention: false });
	return out;
}

// What the person is typing as a mention right before the caret: "hi @ad" gives { start: 3, query: "ad" }.
export function typing(text: string, caret: number): { start: number; query: string } | null {
	const hit = /(?:^|\s)@([^\s@]*)$/.exec(text.slice(0, caret));
	if (!hit) return null;
	return { start: caret - hit[1].length - 1, query: hit[1] };
}

export type Person = { user_id: string; name: string; email: string };

// Who a mention being typed could be: by the start of the address or of a name, at most six.
export function suggest(people: Person[], query: string): Person[] {
	const q = query.toLowerCase();
	return people.filter((p) => p.email.toLowerCase().startsWith(q) || p.name.toLowerCase().split(/\s+/).some((w) => w.startsWith(q)) || p.email.toLowerCase().includes('@' + q)).slice(0, 6);
}

// Wraps every "@address" in the text of rendered HTML so it can be drawn as a mention. Only text between tags is looked at,
// and not inside a link or code, where an address is just an address.
export function markMentions(html: string): string {
	let skip = 0;
	return html
		.split(/(<[^>]*>)/)
		.map((part) => {
			if (part.startsWith('<')) {
				if (/^<(a|code|pre)[\s>]/i.test(part)) skip++;
				else if (/^<\/(a|code|pre)>/i.test(part)) skip = Math.max(0, skip - 1);
				return part;
			}
			return skip ? part : part.replace(mention, (hit) => `<span class="rounded bg-accent px-1 font-medium" data-mention>${hit}</span>`);
		})
		.join('');
}
