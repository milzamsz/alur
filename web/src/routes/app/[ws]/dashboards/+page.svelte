<script lang="ts">
	import ListSkeleton from '#lib/components/list-skeleton.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import type { components } from '#lib/api/schema';

	type Summary = components['schemas']['DashboardSummary'];
	const slug = $derived(page.params.ws ?? '');
	let items = $state<Summary[]>([]);
	let loading = $state(true);
	let failed = $state('');
	let name = $state('');
	let only = $state(false);
	let nameError = $state('');

	async function load() {
		try {
			items = (await ok(client.GET('/api/v2/workspaces/{ws}/dashboards', { params: { path: { ws: slug } } }))).items;
			failed = '';
		} catch (e) {
			failed = errorText(e, m.dash_error());
		} finally {
			loading = false;
		}
	}
	$effect(() => {
		void slug;
		load();
	});
	async function create(e: Event) {
		e.preventDefault();
		nameError = '';
		if (!name.trim()) {
			nameError = m.dash_name();
			return;
		}
		try {
			const d = await ok(client.POST('/api/v2/workspaces/{ws}/dashboards', { params: { path: { ws: slug } }, body: { name, visibility: only ? 'private' : 'shared' } }));
			await goto(`/app/${slug}/dashboards/${d.id}`);
		} catch (err) {
			nameError = errorText(err, m.dash_error_save());
		}
	}
</script>

<svelte:head><title>{m.nav_dashboards()}</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-4xl space-y-6 p-6">
		<h1 class="text-lg font-semibold">{m.nav_dashboards()}</h1>
		<form class="flex flex-wrap items-end gap-3 rounded-lg border p-3" onsubmit={create} aria-label={m.dash_new()}>
			<label class="flex min-w-48 flex-1 flex-col gap-1 text-sm"><span class="text-muted-foreground">{m.dash_name()}</span>
				<input class="h-9 rounded-md border bg-background px-3" bind:value={name} maxlength="80" aria-invalid={nameError ? 'true' : undefined} /></label>
			<label class="flex h-9 items-center gap-2 text-sm"><input type="checkbox" bind:checked={only} />{m.dash_only_me()}</label>
			<button class="h-9 rounded-md bg-primary px-3 text-sm font-medium text-primary-foreground">{m.dash_create()}</button>
			{#if nameError}<p role="alert" class="w-full text-sm text-destructive">{nameError}</p>{/if}
		</form>
		{#if loading}
			<ListSkeleton />
		{:else if failed}
			<p role="alert" class="text-sm">{failed}</p>
		{:else if items.length === 0}
			<div class="rounded-lg border border-dashed p-8 text-center">
				<p class="font-medium">{m.dash_none()}</p>
				<p class="mt-1 text-sm text-muted-foreground">{m.dash_none_hint()}</p>
			</div>
		{:else}
			<ul class="grid gap-3 sm:grid-cols-2" data-testid="dashboards">
				{#each items as d (d.id)}
					<li><a class="block rounded-lg border bg-card p-4 hover:bg-foreground/[.03]" href="/app/{slug}/dashboards/{d.id}">
						<span class="block font-medium">{d.name}</span>
						<span class="text-xs text-muted-foreground">{m.dash_widgets({ count: d.widgets })}{#if d.visibility === 'private'} · {m.dash_private()}{/if}</span>
					</a></li>
				{/each}
			</ul>
		{/if}
	</div>
</div>
