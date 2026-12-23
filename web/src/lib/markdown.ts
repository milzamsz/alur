// A small, safe Markdown renderer for the text of pages and descriptions. Everything is escaped first, so the result
// holds only the tags written here; a link is kept only when it is http(s) or inside the app, and an image only when
// it is inside the app (the page policy lets pages load images from their own origin and nowhere else).
const esc = (s: string) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');

function safeHref(u: string): string | null {
	const url = u.trim();
	if (/^https?:\/\/[^\s]+$/i.test(url) || /^\/(?!\/)[^\s]*$/.test(url)) return url;
	return null;
}

// Inline marks. The text is escaped before anything is looked for, and no pattern can write a tag of its own.
export function inline(text: string): string {
	const codes: string[] = [];
	let t = esc(text).replace(/`([^`\n]+)`/g, (_, c) => {
		codes.push(c);
		return `\u0000${codes.length - 1}\u0000`;
	});
	t = t.replace(/!\[([^\]]*)\]\(([^)\s]+)\)/g, (m, alt, url) => {
		const href = safeHref(url.replace(/&amp;/g, '&'));
		if (!href) return m;
		if (href.startsWith('/')) return `<img src="${esc(href)}" alt="${alt}" class="max-w-full rounded" loading="lazy">`;
		// An outside image would not load under the page policy: it shows as a link to it.
		return `<a href="${esc(href)}" target="_blank" rel="noopener noreferrer" class="underline underline-offset-2">${alt || href}</a>`;
	});
	t = t.replace(/\[([^\]]+)\]\(([^)\s]+)\)/g, (m, label, url) => {
		const href = safeHref(url.replace(/&amp;/g, '&'));
		if (!href) return m;
		const ext = !href.startsWith('/');
		return `<a href="${esc(href)}"${ext ? ' target="_blank" rel="noopener noreferrer"' : ''} class="underline underline-offset-2">${label}</a>`;
	});
	t = t
		.replace(/\*\*([^*\n]+)\*\*/g, '<strong>$1</strong>')
		.replace(/(^|[^*])\*([^*\n]+)\*(?!\*)/g, '$1<em>$2</em>')
		.replace(/~~([^~\n]+)~~/g, '<del>$1</del>')
		.replace(/&lt;u&gt;([^<\n]+?)&lt;\/u&gt;/g, '<u>$1</u>')
		.replace(/\$([^$\n]+)\$/g, '<code class="font-serif italic">$1</code>');
	return t.replace(/\u0000(\d+)\u0000/g, (_, i) => `<code class="rounded bg-muted px-1 py-0.5 font-mono text-[0.9em]">${codes[Number(i)]}</code>`);
}

const heading = /^(#{1,6})\s+(.*)$/;
const bullet = /^\s*[-*]\s+(.*)$/;
const todo = /^\s*[-*]\s+\[([ xX])\]\s+(.*)$/;
const ordered = /^\s*\d+[.)]\s+(.*)$/;
const rule = /^\s*(---+|\*\*\*+|___+)\s*$/;
const tableRow = /^\s*\|.*\|\s*$/;
const tableSep = /^\s*\|(\s*:?-{3,}:?\s*\|)+\s*$/;
const sizes = ['', 'text-2xl font-semibold', 'text-xl font-semibold', 'text-lg font-semibold', 'text-base font-semibold', 'text-sm font-semibold', 'text-sm font-medium'];

const cells = (row: string) => row.trim().replace(/^\|/, '').replace(/\|$/, '').split('|').map((c) => c.trim());
const slug = (s: string) => s.toLowerCase().replace(/[^\p{L}\p{N}]+/gu, '-').replace(/^-|-$/g, '');

export function render(source: string): string {
	const lines = source.replace(/\r\n?/g, '\n').split('\n');
	const out: string[] = [];
	const heads: { level: number; text: string; id: string }[] = [];
	let i = 0;
	let tocAt = -1;
	while (i < lines.length) {
		const line = lines[i];
		if (/^\s*$/.test(line)) {
			i++;
			continue;
		}
		const fence = /^\s*```(\w*)\s*$/.exec(line);
		if (fence) {
			const body: string[] = [];
			i++;
			while (i < lines.length && !/^\s*```\s*$/.test(lines[i])) body.push(lines[i++]);
			i++;
			out.push(`<pre class="overflow-x-auto rounded-md bg-muted p-3 font-mono text-xs" data-lang="${esc(fence[1])}"><code>${esc(body.join('\n'))}</code></pre>`);
			continue;
		}
		if (/^\s*\$\$\s*$/.test(line)) {
			const body: string[] = [];
			i++;
			while (i < lines.length && !/^\s*\$\$\s*$/.test(lines[i])) body.push(lines[i++]);
			i++;
			out.push(`<pre class="overflow-x-auto rounded-md border p-3 text-center font-serif italic">${esc(body.join('\n'))}</pre>`);
			continue;
		}
		if (/^\s*\[TOC\]\s*$/i.test(line)) {
			tocAt = out.length;
			out.push('');
			i++;
			continue;
		}
		const h = heading.exec(line);
		if (h) {
			const level = h[1].length;
			const id = `h-${slug(h[2]) || heads.length}`;
			heads.push({ level, text: h[2], id });
			out.push(`<h${level} id="${esc(id)}" class="mt-4 mb-1 ${sizes[level]}">${inline(h[2])}</h${level}>`);
			i++;
			continue;
		}
		if (rule.test(line)) {
			out.push('<hr class="my-4">');
			i++;
			continue;
		}
		if (/^\s*<details>\s*$/i.test(line)) {
			const sum = /^\s*<summary>(.*)<\/summary>\s*$/i.exec(lines[i + 1] ?? '');
			const body: string[] = [];
			i += sum ? 2 : 1;
			while (i < lines.length && !/^\s*<\/details>\s*$/i.test(lines[i])) body.push(lines[i++]);
			i++;
			out.push(`<details class="my-2 rounded-md border px-3 py-2"><summary class="cursor-pointer font-medium">${inline(sum?.[1] ?? '')}</summary><div class="mt-2">${render(body.join('\n'))}</div></details>`);
			continue;
		}
		if (/^\s*>/.test(line)) {
			const body: string[] = [];
			while (i < lines.length && /^\s*>/.test(lines[i])) body.push(lines[i++].replace(/^\s*>\s?/, ''));
			out.push(`<blockquote class="my-2 border-l-4 pl-3 text-muted-foreground">${render(body.join('\n'))}</blockquote>`);
			continue;
		}
		if (tableRow.test(line) && tableSep.test(lines[i + 1] ?? '')) {
			const head = cells(line);
			i += 2;
			const rows: string[][] = [];
			while (i < lines.length && tableRow.test(lines[i])) rows.push(cells(lines[i++]));
			out.push(
				`<div class="my-2 overflow-x-auto"><table class="w-full border-collapse text-sm"><thead><tr>${head.map((c) => `<th class="border px-2 py-1 text-left font-medium">${inline(c)}</th>`).join('')}</tr></thead><tbody>${rows
					.map((r) => `<tr>${head.map((_, k) => `<td class="border px-2 py-1">${inline(r[k] ?? '')}</td>`).join('')}</tr>`)
					.join('')}</tbody></table></div>`
			);
			continue;
		}
		if (todo.test(line)) {
			const items: string[] = [];
			while (i < lines.length && todo.test(lines[i])) {
				const m = todo.exec(lines[i++])!;
				const done = m[1].toLowerCase() === 'x';
				items.push(`<li class="flex items-start gap-2"><input type="checkbox" disabled ${done ? 'checked' : ''} class="mt-1"><span class="${done ? 'text-muted-foreground line-through' : ''}">${inline(m[2])}</span></li>`);
			}
			out.push(`<ul class="my-2 space-y-1">${items.join('')}</ul>`);
			continue;
		}
		if (bullet.test(line)) {
			const items: string[] = [];
			while (i < lines.length && bullet.test(lines[i]) && !todo.test(lines[i])) items.push(`<li>${inline(bullet.exec(lines[i++])![1])}</li>`);
			out.push(`<ul class="my-2 list-disc pl-6">${items.join('')}</ul>`);
			continue;
		}
		if (ordered.test(line)) {
			const items: string[] = [];
			while (i < lines.length && ordered.test(lines[i])) items.push(`<li>${inline(ordered.exec(lines[i++])![1])}</li>`);
			out.push(`<ol class="my-2 list-decimal pl-6">${items.join('')}</ol>`);
			continue;
		}
		const para: string[] = [];
		while (i < lines.length && !/^\s*$/.test(lines[i]) && !heading.test(lines[i]) && !/^\s*(```|\$\$|>|<details>)/.test(lines[i]) && !rule.test(lines[i]) && !bullet.test(lines[i]) && !ordered.test(lines[i]) && !(tableRow.test(lines[i]) && tableSep.test(lines[i + 1] ?? ''))) para.push(lines[i++]);
		if (para.length === 0) para.push(lines[i++]);
		out.push(`<p class="my-2 leading-7">${para.map(inline).join('<br>')}</p>`);
	}
	if (tocAt >= 0) {
		out[tocAt] = heads.length
			? `<nav class="my-3 rounded-md border p-3 text-sm"><ul class="space-y-0.5">${heads.map((x) => `<li style="padding-left:${(x.level - 1) * 12}px"><a class="underline-offset-2 hover:underline" href="#${esc(x.id)}">${inline(x.text)}</a></li>`).join('')}</ul></nav>`
			: '';
	}
	return out.join('\n');
}
