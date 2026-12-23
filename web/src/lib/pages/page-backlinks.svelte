<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { onLive, debounced } from '#lib/live.svelte';
	import type { components } from '#lib/api/schema';

	type Backlink = components['schemas']['PageBacklink'];

	// The work items a page is linked to, as identifiers that open the item beside the list of its project. Only the
	// items the reader may see are listed.
	let { slug, page }: { slug: string; page: string } = $props();

	let items = $state<Backlink[]>([]);
	let loading = $state(true);
	let error = $state('');

	async function load() {
		try {
			items = (await ok(client.GET('/api/v2/workspaces/{ws}/pages/{id}/work-items', { params: { path: { ws: slug, id: page } } }))).items;
			error = '';
		} catch (e) {
			error = errorText(e, m.wib_error());
		} finally {
			loading = false;
		}
	}
	$effect(() => {
		void page;
		loading = true;
		load();
	});
	const soon = debounced(load);
	$effect(() => onLive((e) => (e.type === 'work_item.updated' || e.type === 'resync') && soon()));

	const peek = (b: Backlink) => `/app/${slug}/projects/${b.project}/work-items?peek=${b.identifier.slice(b.identifier.lastIndexOf('-') + 1)}`;
</script>

<section class="space-y-2 border-t pt-4" aria-labelledby="wib-h" data-testid="page-backlinks">
	<h2 id="wib-h" class="text-sm font-medium">{m.wib_title()}</h2>
	{#if loading}
		<p class="text-sm text-muted-foreground" role="status">{m.common_loading()}</p>
	{:else if error}
		<p class="text-sm text-red-700 dark:text-red-400" role="alert">{error} <button type="button" class="underline" onclick={load}>{m.wip_retry()}</button></p>
	{:else if items.length === 0}
		<p class="text-sm text-muted-foreground" data-testid="page-backlinks-empty">{m.wib_none()}</p>
	{:else}
		<ul class="space-y-1">
			{#each items as b (b.id)}
				<li class="flex items-center gap-2 text-sm">
					<a class="shrink-0 font-mono text-xs underline" href={peek(b)} aria-label={m.wib_open({ id: b.identifier, title: b.title })}>{b.identifier}</a>
					<span class="min-w-0 flex-1 truncate">{b.title}</span>
					<span class="shrink-0 rounded-full border px-2 text-xs text-muted-foreground">{b.state}</span>
				</li>
			{/each}
		</ul>
	{/if}
</section>
