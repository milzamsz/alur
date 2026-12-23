<script lang="ts">
	import { confirmDialog } from '#lib/confirm.svelte';
	import XIcon from '@lucide/svelte/icons/x';
	import EmptyStep from '#lib/components/app/empty-step.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { errorText } from '#lib/errors';
	import { client, ok } from '#lib/api';
	import { filterKeys, type Filters } from '#lib/views/filters';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import type { components } from '#lib/api/schema';

	type View = components['schemas']['View'];
	const slug = $derived(page.params.ws ?? '');
	const ref = $derived(page.params.ref ?? '');
	let views = $state<View[]>([]);
	let loading = $state(true);

	async function load() {
		try {
			views = (await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/views', { params: { path: { ws: slug, ref } } }))).items;
		} catch (e) {
			toast.error(errorText(e, m.views_page_error()));
		} finally {
			loading = false;
		}
	}
	onMount(load);

	// A saved view is the filters and layout on the work item list, plus its id so the list knows which view is open.
	function link(v: View) {
		const q = new URLSearchParams();
		const f = v.filters as Filters;
		for (const k of filterKeys) if (f[k]) q.set(k, f[k]!);
		if (v.layout !== 'list') q.set('layout', v.layout);
		q.set('view', v.id);
		return `/app/${slug}/projects/${ref}/work-items?${q}`;
	}
	async function remove(v: View) {
		if (!(await confirmDialog({ title: m.views_page_confirm({ name: v.name }), action: m.confirm_ok() }))) return;
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/views/{id}', { params: { path: { ws: slug, ref, id: v.id } } }));
			toast.success(m.views_page_deleted());
			await load();
		} catch (e) {
			toast.error(errorText(e, m.views_page_error_delete()));
		}
	}
</script>

<div class="h-full overflow-y-auto">
	<ul class="mx-auto max-w-3xl divide-y" data-testid="views">
		{#each views as v (v.id)}
			<li class="flex items-center gap-3 px-4 py-3 text-sm">
				<a class="min-w-0 flex-1 truncate font-medium hover:underline" href={link(v)}>{v.name}</a>
				<span class="rounded bg-muted px-1.5 py-0.5 text-xs text-muted-foreground">{v.visibility === 'private' ? m.views_page_private() : m.views_page_shared()}</span>
				<span class="text-xs capitalize text-muted-foreground">{v.layout}</span>
				{#if v.mine}<button class="text-xs text-muted-foreground hover:text-destructive" aria-label={m.views_page_delete({ name: v.name })} onclick={() => remove(v)}><XIcon class="size-3.5" aria-hidden="true" /></button>{/if}
			</li>
		{:else}
			{#if !loading}<li><EmptyStep text={m.views_page_none()} label={m.views_page_first()} href="/app/{slug}/projects/{ref}/work-items" /></li>{/if}
		{/each}
	</ul>
</div>

<svelte:head>
	<title>{m.nav_views()}</title>
</svelte:head>
