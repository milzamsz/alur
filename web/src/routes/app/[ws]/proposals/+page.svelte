<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import ListSkeleton from '#lib/components/list-skeleton.svelte';
	import type { ProposalSummary } from '#lib/proposals/model';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { onMount } from 'svelte';
	import ClipboardListIcon from '@lucide/svelte/icons/clipboard-list';

	const slug = $derived(page.params.ws ?? '');
	const statuses = ['', 'proposed', 'applied', 'rejected'] as const;
	let status = $state<(typeof statuses)[number]>('');
	let items = $state<ProposalSummary[]>([]);
	let loading = $state(true);
	let error = $state('');

	const statusLabel = (s: string) => ({ proposed: m.prop_status_proposed(), applied: m.prop_status_applied(), rejected: m.prop_status_rejected() })[s] ?? s;
	const filterLabel = (s: string) => ({ '': m.prop_filter_all(), proposed: m.prop_filter_proposed(), applied: m.prop_filter_applied(), rejected: m.prop_filter_rejected() })[s] ?? s;
	const when = (iso: string) => new Intl.DateTimeFormat(getLocale(), { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }).format(new Date(iso));

	async function load() {
		loading = true;
		try {
			const query = status ? { status } : {};
			items = (await ok(client.GET('/api/v2/workspaces/{ws}/proposals', { params: { path: { ws: slug }, query } }))).items;
			error = '';
		} catch (e) {
			error = errorText(e, m.prop_error_load());
		} finally {
			loading = false;
		}
	}
	onMount(load);
</script>

<div class="flex h-full flex-col">
	<header class="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b px-4 py-2">
		<h1 class="text-sm font-medium">{m.prop_heading()}</h1>
		<div class="flex gap-1" role="group" aria-label={m.prop_filter()}>
			{#each statuses as s (s)}
				<button
					class="rounded-md px-2.5 py-1 text-sm hover:bg-accent/50 {status === s ? 'bg-accent font-medium' : 'text-muted-foreground'}"
					aria-pressed={status === s}
					data-testid="proposal-filter"
					onclick={() => {
						status = s;
						load();
					}}>{filterLabel(s)}</button
				>
			{/each}
		</div>
	</header>
	<div class="flex-1 overflow-y-auto p-4">
		<p class="mb-4 max-w-2xl text-sm text-muted-foreground">{m.prop_intro()}</p>
		{#if error}<p class="text-sm text-destructive" role="alert">{error}</p>{/if}
		{#if loading}
			<ListSkeleton />
		{:else if items.length === 0 && !error}
			<p class="flex flex-col items-center gap-3 px-4 py-16 text-center text-sm text-muted-foreground" data-testid="proposals-empty"><ClipboardListIcon class="size-8 opacity-50" aria-hidden="true" />{m.prop_empty()}</p>
		{:else}
			<div class="overflow-x-auto">
				<table class="w-full min-w-[34rem] text-sm" data-testid="proposals-table">
					<thead class="text-left text-xs text-muted-foreground">
						<tr>
							<th class="py-2 pr-3 font-medium" scope="col">{m.prop_col_title()}</th>
							<th class="py-2 pr-3 font-medium" scope="col">{m.prop_col_project()}</th>
							<th class="py-2 pr-3 font-medium" scope="col">{m.prop_col_status()}</th>
							<th class="py-2 pr-3 text-right font-medium" scope="col">{m.prop_col_changes()}</th>
							<th class="py-2 pr-3 font-medium" scope="col">{m.prop_col_by()}</th>
							<th class="py-2 font-medium" scope="col">{m.prop_col_when()}</th>
						</tr>
					</thead>
					<tbody class="divide-y">
						{#each items as p (p.id)}
							<tr>
								<td class="max-w-xs py-2 pr-3"><a class="font-medium hover:underline" href="/app/{slug}/proposals/{p.id}">{p.title}</a></td>
								<td class="py-2 pr-3"><span class="font-mono text-xs">{p.project.identifier}</span> <span class="text-muted-foreground">{p.project.name}</span></td>
								<td class="py-2 pr-3"><span class="rounded-full border px-2 py-0.5 text-xs">{statusLabel(p.status)}</span></td>
								<td class="py-2 pr-3 text-right tabular-nums">{p.operations}</td>
								<td class="py-2 pr-3 text-muted-foreground">{p.created_by}</td>
								<td class="py-2 whitespace-nowrap text-muted-foreground">{when(p.created_at)}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</div>
</div>

<svelte:head><title>{m.title_proposals()}</title></svelte:head>
