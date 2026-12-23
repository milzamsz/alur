<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { errorText } from '#lib/errors';
	import { client, ok } from '#lib/api';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import BoxIcon from '@lucide/svelte/icons/list-checks';
	import FileIcon from '@lucide/svelte/icons/file-text';
	import FolderIcon from '@lucide/svelte/icons/folder-kanban';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import type { components } from '#lib/api/schema';

	type Recent = components['schemas']['Recent'];
	let { slug }: { slug: string } = $props();
	let items = $state<Recent[]>([]);
	let loading = $state(true);
	let kind = $state<'' | Recent['kind']>('');

	async function load() {
		try {
			items = (await ok(client.GET('/api/v2/workspaces/{ws}/recents', { params: { path: { ws: slug }, query: kind ? { kind } : {} } }))).items;
		} catch (e) {
			toast.error(errorText(e, m.home_recents_error()));
		} finally {
			loading = false;
		}
	}
	onMount(load);

	const href = (r: Recent) =>
		r.kind === 'work_item' ? `/app/${slug}/projects/${r.project}/work-items?peek=${r.sequence}` : r.kind === 'page' ? (r.project ? `/app/${slug}/projects/${r.project}/pages?page=${r.id}` : `/app/${slug}/wiki?page=${r.id}`) : `/app/${slug}/projects/${r.project}/work-items`;
	const rtf = $derived(new Intl.RelativeTimeFormat(getLocale(), { numeric: 'auto' }));
	function ago(iso: string) {
		const s = Math.round((new Date(iso).getTime() - Date.now()) / 1000);
		const a = Math.abs(s);
		if (a < 60) return rtf.format(Math.round(s / 1) , 'second');
		if (a < 3600) return rtf.format(Math.round(s / 60), 'minute');
		if (a < 86400) return rtf.format(Math.round(s / 3600), 'hour');
		return rtf.format(Math.round(s / 86400), 'day');
	}
</script>

<section aria-labelledby="hw-rc" data-testid="recents">
	<div class="mb-3 flex items-center justify-between">
		<h2 id="hw-rc" class="text-sm font-medium">{m.hw_recents()}</h2>
		<select class="h-8 rounded-md border bg-background px-2 text-xs" aria-label={m.home_recents_filter()} bind:value={kind} onchange={load}>
			<option value="">{m.home_recents_all()}</option>
			<option value="work_item">{m.home_recents_items()}</option>
			<option value="page">{m.home_recents_pages()}</option>
			<option value="project">{m.home_recents_projects()}</option>
		</select>
	</div>
	<ul class="divide-y rounded-lg border">
		{#each items as r (r.kind + r.id)}
			<li>
				<a href={href(r)} class="flex items-center gap-3 px-4 py-2.5 text-sm hover:bg-accent/50">
					<span class="text-muted-foreground">{#if r.kind === 'work_item'}<BoxIcon class="size-4" aria-hidden="true" />{:else if r.kind === 'page'}<FileIcon class="size-4" aria-hidden="true" />{:else}<FolderIcon class="size-4" aria-hidden="true" />{/if}</span>
					{#if r.kind === 'work_item'}<span class="w-20 shrink-0 text-xs text-muted-foreground">{r.label}</span>{/if}
					<span class="min-w-0 flex-1 truncate font-medium">{r.title}</span>
					<time class="shrink-0 text-xs text-muted-foreground" datetime={r.visited_at}>{ago(r.visited_at)}</time>
				</a>
			</li>
		{:else}
			{#if !loading}<li class="px-4 py-8 text-center text-sm text-muted-foreground">{m.home_recents_none()}</li>{/if}
		{/each}
	</ul>
</section>
