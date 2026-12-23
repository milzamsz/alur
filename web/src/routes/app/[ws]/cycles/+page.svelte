<script lang="ts">
	import ListSkeleton from '#lib/components/list-skeleton.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { onLive, debounced } from '#lib/live.svelte';
	import { formatDate } from '#lib/priority';
	import type { components } from '#lib/api/schema';

	type Active = components['schemas']['ActiveCycle'];
	const slug = $derived(page.params.ws ?? '');
	let items = $state<Active[]>([]);
	let loading = $state(true);
	let failed = $state('');

	async function load() {
		try {
			items = (await ok(client.GET('/api/v2/workspaces/{ws}/cycles/active', { params: { path: { ws: slug } } }))).items;
			failed = '';
		} catch (e) {
			failed = errorText(e, m.ac_error());
		} finally {
			loading = false;
		}
	}
	$effect(() => {
		void slug;
		load();
	});
	const soon = debounced(load);
	$effect(() => onLive((e) => (/^(work_item|cycle)\./.test(e.type) || e.type === 'resync') && soon()));

	const total = (c: Active) => Object.values(c.progress ?? {}).reduce((n, x) => n + x, 0);
	const done = (c: Active) => (c.progress?.completed ?? 0) + (c.progress?.cancelled ?? 0);
	const pct = (c: Active) => (total(c) ? Math.round((done(c) / total(c)) * 100) : 0);
	const daysLeft = (c: Active) => (c.end_date ? Math.max(0, Math.ceil((new Date(c.end_date).getTime() - Date.now()) / 864e5)) : 0);
</script>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-5xl space-y-6 p-6">
		<h1 class="text-lg font-semibold">{m.nav_active_cycles()}</h1>
		{#if loading}
			<ListSkeleton />
		{:else if failed}
			<p role="alert" class="text-sm">{failed}</p>
		{:else if items.length === 0}
			<div class="rounded-lg border border-dashed p-8 text-center">
				<p class="font-medium">{m.ac_none()}</p>
				<p class="mt-1 text-sm text-muted-foreground">{m.ac_none_hint()}</p>
			</div>
		{:else}
			<ul class="grid gap-4 md:grid-cols-2" data-testid="active-cycles">
				{#each items as c (c.id)}
					<li class="rounded-lg border p-4">
						<a class="block space-y-3" href="/app/{slug}/projects/{c.project}/cycles">
							<div class="flex items-center gap-2 text-xs text-muted-foreground">
								<span class="grid size-5 place-items-center rounded bg-muted text-[10px] font-semibold text-foreground">{c.project.slice(0, 1)}</span>
								<span>{c.project_name}</span>
							</div>
							<div class="flex items-baseline justify-between gap-3">
								<h2 class="font-medium">{c.name}</h2>
								<span class="shrink-0 text-xs text-muted-foreground">{m.ac_ends({ date: c.end_date ? formatDate(c.end_date) : '' })}</span>
							</div>
							<div class="h-2 overflow-hidden rounded-full bg-muted" role="progressbar" aria-label={m.ac_progress({ done: done(c), total: total(c) })} aria-valuenow={pct(c)} aria-valuemin="0" aria-valuemax="100">
								<div class="h-full rounded-full bg-primary/70" style="width:{pct(c)}%"></div>
							</div>
							<div class="flex justify-between text-xs text-muted-foreground">
								<span>{m.ac_progress({ done: done(c), total: total(c) })}</span>
								<span>{m.ac_left({ count: daysLeft(c) })}</span>
							</div>
						</a>
					</li>
				{/each}
			</ul>
		{/if}
	</div>
</div>

<svelte:head>
	<title>{m.title_active_cycles()}</title>
</svelte:head>
