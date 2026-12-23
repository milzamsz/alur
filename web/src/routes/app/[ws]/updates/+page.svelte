<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { errorText } from '#lib/errors';
	import { client, ok } from '#lib/api';
	import UpdateCard from '#lib/update-card.svelte';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import type { components } from '#lib/api/schema';

	type Update = components['schemas']['ModuleUpdate'];
	const slug = $derived(page.params.ws ?? '');
	let items = $state<Update[]>([]);
	let people = $state<Record<string, string>>({});
	let loading = $state(true);

	onMount(async () => {
		try {
			items = (await ok(client.GET('/api/v2/workspaces/{ws}/updates', { params: { path: { ws: slug } } }))).items;
			try {
				people = Object.fromEntries((await ok(client.GET('/api/v2/workspaces/{ws}/members', { params: { path: { ws: slug } } }))).items.map((p) => [p.user_id, p.name || p.email]));
			} catch {
				/* a guest does not see the list */
			}
		} catch (e) {
			toast.error(errorText(e, m.upd_error_load()));
		} finally {
			loading = false;
		}
	});
</script>

<div class="flex h-full flex-col">
	<header class="flex h-12 shrink-0 items-center gap-2 border-b px-4 text-sm">
		<span class="font-medium">{m.nav_updates()}</span>
		<span class="ml-2 hidden text-xs text-muted-foreground md:inline">{m.upd_feed_hint()}</span>
	</header>
	<div class="flex-1 overflow-y-auto">
		<div class="mx-auto max-w-3xl divide-y" data-testid="feed">
			{#each items as u (u.id)}
				<UpdateCard update={u} author={people[u.author_id] ?? ''} where={m.upd_in({ project: u.project, module: u.module.name })} />
			{:else}
				{#if !loading}<p class="px-4 py-20 text-center text-sm text-muted-foreground">{m.upd_feed_none()}</p>{/if}
			{/each}
		</div>
	</div>
</div>

<svelte:head>
	<title>{m.nav_updates()}</title>
</svelte:head>
