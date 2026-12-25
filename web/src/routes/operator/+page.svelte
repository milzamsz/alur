<script lang="ts">
	import { goto } from '$app/navigation';
	import { client, ok } from '#lib/api';
	import { loadSession, session } from '#lib/session.svelte';
	import type { components } from '#lib/api/schema';
	import { onMount } from 'svelte';

	let allowed = $state<boolean | null>(null);
	let adoption = $state<components['schemas']['Adoption'] | null>(null);

	onMount(async () => {
		if (!session.loaded && !(await loadSession())) return goto('/auth', { replaceState: true });
		try {
			adoption = await ok(client.GET('/api/v2/operator/adoption'));
			allowed = true;
		} catch {
			allowed = false; // to anyone who is not an operator the page does not exist
		}
	});
</script>

{#if allowed === null}
	<p class="p-8 text-sm text-muted-foreground">Loading…</p>
{:else if !allowed}
	<p class="p-8 text-sm" role="alert">This page does not exist.</p>
{:else if adoption}
	<section class="mx-auto max-w-3xl px-6 py-8">
		<h1 class="mb-3 text-lg font-semibold">How far workspaces get</h1>
		<dl class="grid grid-cols-[12rem_1fr] gap-y-1 text-sm" data-testid="operator-adoption">
			<dt class="text-muted-foreground">Workspaces</dt><dd>{adoption.workspaces} ({adoption.new_last_30_days} new in 30 days)</dd>
			<dt class="text-muted-foreground">With a project</dt><dd>{adoption.with_project}</dd>
			<dt class="text-muted-foreground">With five work items</dt><dd>{adoption.with_five_work_items}</dd>
			<dt class="text-muted-foreground">With a page</dt><dd>{adoption.with_page}</dd>
			<dt class="text-muted-foreground">With a colleague</dt><dd>{adoption.with_colleague}</dd>
			<dt class="text-muted-foreground">Activated</dt><dd>{adoption.activated}</dd>
			<dt class="text-muted-foreground">Hours to activate</dt><dd>{adoption.activated ? `median ${adoption.median_hours_to_activation.toFixed(1)}, slowest tenth ${adoption.p90_hours_to_activation.toFixed(1)}` : 'no workspace has activated yet'}</dd>
		</dl>
		{#if adoption.cohorts.length}
			<table class="mt-4 w-full text-sm" data-testid="operator-cohorts">
				<caption class="mb-1 text-left text-xs text-muted-foreground">By the month the workspace was created. Months with fewer than 5 workspaces are not shown.</caption>
				<thead><tr class="text-left text-xs text-muted-foreground"><th class="py-1 font-normal">Month</th><th class="font-normal">Workspaces</th><th class="font-normal">Activated</th></tr></thead>
				<tbody>
					{#each adoption.cohorts as c (c.month)}
						<tr class="border-t"><td class="py-1">{c.month}</td><td>{c.workspaces}</td><td>{c.activated} ({Math.round((100 * c.activated) / c.workspaces)}%)</td></tr>
					{/each}
				</tbody>
			</table>
		{/if}
	</section>
{/if}

<svelte:head>
	<title>Adoption · Alur</title>
</svelte:head>
