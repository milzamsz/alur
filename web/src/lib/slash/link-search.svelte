<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { client } from '#lib/api';
	import { workspace } from '#lib/workspace.svelte';

	// Finds a work item or a page of the workspace and hands back the Markdown link to it. The search is the server's, so
	// only what the person may see is found.
	let { slug, kind, x, y, onpick, oncancel }: { slug: string; kind: 'work_item' | 'page'; x: number; y: number; onpick: (markdown: string) => void; oncancel: () => void } = $props();
	let q = $state('');
	let hits = $state<{ text: string; href: string }[]>([]);
	let asked = 0;
	let index = $state(0);
	let box: HTMLInputElement | undefined = $state();
	$effect(() => box?.focus());

	$effect(() => {
		const word = q.trim();
		if (word.length < 2) {
			hits = [];
			return;
		}
		const mine = ++asked;
		const t = setTimeout(async () => {
			const { data } = await client.GET('/api/v2/workspaces/{ws}/search', { params: { path: { ws: slug }, query: { q: word } } });
			if (mine !== asked) return;
			const out: { text: string; href: string }[] = [];
			for (const h of data?.items ?? []) {
				if (h.kind !== kind) continue;
				const project = workspace.projects.find((p) => p.id === h.project_id);
				if (kind === 'page') out.push({ text: h.title || '…', href: project ? `/app/${slug}/projects/${project.identifier}/pages?page=${h.id}` : `/app/${slug}/wiki?page=${h.id}` });
				else if (project) out.push({ text: `${h.identifier} ${h.title}`, href: `/app/${slug}/projects/${project.identifier}/work-items?peek=${h.identifier.slice(h.identifier.lastIndexOf('-') + 1)}` });
			}
			hits = out.slice(0, 8);
			index = 0;
		}, 200);
		return () => clearTimeout(t);
	});
	const pick = (h: { text: string; href: string }) => onpick(`[${h.text.replace(/[\[\]]/g, '')}](${h.href})`);
	function key(e: KeyboardEvent) {
		if (e.key === 'Escape') oncancel();
		else if (e.key === 'ArrowDown') (e.preventDefault(), (index = Math.min(index + 1, hits.length - 1)));
		else if (e.key === 'ArrowUp') (e.preventDefault(), (index = Math.max(index - 1, 0)));
		else if (e.key === 'Enter' && hits[index]) (e.preventDefault(), pick(hits[index]));
	}
</script>

<svelte:window onkeydown={(e) => e.key === 'Escape' && oncancel()} />

<div class="fixed z-50 w-80 rounded-lg border bg-popover p-2 text-sm shadow-lg" style="left: {x}px; top: {y}px" data-testid="link-search" role="dialog" aria-label={kind === 'page' ? m.ls_page() : m.ls_work_item()}>
	<input class="h-9 w-full rounded-md border bg-background px-3" bind:this={box} bind:value={q} placeholder={m.ls_placeholder()} aria-label={m.ls_search()} onkeydown={key} />
	<ul class="mt-1 max-h-56 overflow-y-auto" role="listbox" aria-label={m.ls_search()}>
		{#each hits as h, i (h.href)}
			<li role="option" aria-selected={i === index} class="cursor-pointer truncate rounded-md px-2 py-1.5 {i === index ? 'bg-accent' : 'hover:bg-foreground/5'}" onmousedown={(e) => (e.preventDefault(), pick(h))}>{h.text}</li>
		{:else}
			{#if q.trim().length >= 2}<li class="px-2 py-1.5 text-muted-foreground">{m.ls_none()}</li>{/if}
		{/each}
	</ul>
</div>
