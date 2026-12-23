<script lang="ts">
	import { confirmDialog } from '#lib/confirm.svelte';
	import XIcon from '@lucide/svelte/icons/x';
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { errorText } from '#lib/errors';
	import { client, ok } from '#lib/api';
	import { newItem, openNewItem, type Draft } from '#lib/new-item.svelte';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';

	const slug = $derived(page.params.ws ?? '');
	let drafts = $state<Draft[]>([]);
	let loading = $state(true);

	async function load() {
		try {
			drafts = (await ok(client.GET('/api/v2/workspaces/{ws}/drafts', { params: { path: { ws: slug } } }))).items;
		} catch (e) {
			toast.error(errorText(e, m.drafts_error()));
		} finally {
			loading = false;
		}
	}
	onMount(load);
	// A draft finished or changed in the modal changes this list: look again when the modal closes.
	let wasOpen = false;
	$effect(() => {
		const open = newItem.open;
		if (wasOpen && !open) load();
		wasOpen = open;
	});

	async function remove(d: Draft) {
		if (!(await confirmDialog({ title: m.drafts_confirm(), action: m.confirm_ok() }))) return;
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/drafts/{id}', { params: { path: { ws: slug, id: d.id } } }));
			toast.success(m.drafts_deleted());
			await load();
		} catch (e) {
			toast.error(errorText(e, m.drafts_error_delete()));
		}
	}
	const when = (iso: string) => new Date(iso).toLocaleString(getLocale(), { dateStyle: 'medium', timeStyle: 'short' });
</script>

<div class="flex h-full flex-col">
	<header class="flex h-12 shrink-0 items-center gap-2 border-b px-4 text-sm">
		<span class="font-medium">{m.drafts_title()}</span>
		{#if !loading}<span class="rounded bg-muted px-1.5 text-xs text-muted-foreground" data-testid="count">{drafts.length}</span>{/if}
		<span class="ml-2 hidden text-xs text-muted-foreground md:inline">{m.drafts_hint()}</span>
	</header>
	<div class="flex-1 overflow-y-auto">
		<ul data-testid="drafts">
			{#each drafts as d (d.id)}
				{@const name = d.title.trim() || m.drafts_untitled()}
				<li class="flex items-center gap-3 border-b px-4 py-3 text-sm hover:bg-accent/50">
					<button class="min-w-0 flex-1 text-left" aria-label={m.drafts_open({ title: name })} onclick={() => openNewItem(d.project ?? '', d)}>
						<span class="block truncate font-medium">{name}</span>
						{#if d.description.trim()}<span class="block truncate text-xs text-muted-foreground">{d.description}</span>{/if}
					</button>
					<span class="shrink-0 rounded bg-muted px-1.5 py-0.5 text-xs text-muted-foreground">{d.project ?? m.drafts_no_project()}</span>
					<time class="hidden shrink-0 text-xs text-muted-foreground sm:block" datetime={d.updated_at}>{when(d.updated_at)}</time>
					<button class="shrink-0 text-xs text-muted-foreground hover:text-destructive" aria-label={m.drafts_delete({ title: name })} onclick={() => remove(d)}><XIcon class="size-3.5" aria-hidden="true" /></button>
				</li>
			{:else}
				{#if !loading}<li class="px-4 py-20 text-center text-sm text-muted-foreground">{m.drafts_none()}</li>{/if}
			{/each}
		</ul>
	</div>
</div>

<svelte:head>
	<title>{m.drafts_title()}</title>
</svelte:head>
