<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { client, ok } from '#lib/api';
	import { session } from '#lib/session.svelte';
	import type { components } from '#lib/api/schema';

	const slug = $derived(page.params.ws ?? '');
	const staff = $derived(['owner', 'admin'].includes(session.workspaces.find((w) => w.slug === slug)?.role ?? ''));
	let scope = $state<'me' | 'workspace'>('me');
	let by = $state<'features' | 'users' | 'agents'>('features');
	let data = $state<components['schemas']['AiUsage'] | null>(null);
	const days = 30;
	$effect(() => {
		const s = scope;
		ok(client.GET('/api/v2/workspaces/{ws}/ai/usage', { params: { path: { ws: slug }, query: { scope: s, days } } }))
			.then((r) => (data = r))
			.catch(() => (data = null));
	});
	const kindName = (k: string) => ({ ask: m.aiw_kind_ask(), summary: m.aiw_kind_summary(), suggest: m.aiw_kind_suggest(), write: m.aia_feature_write(), agent: m.aia_feature_agent() })[k] ?? k;
	const rows = $derived(!data ? [] : by === 'features' ? Object.entries(data.kinds).map(([k, n]) => ({ name: kindName(k), count: n })).sort((a, b) => b.count - a.count) : by === 'users' ? data.users : data.agents);
	const tab = (on: boolean) => 'border-b-2 px-3 py-2 text-sm ' + (on ? 'border-foreground font-medium' : 'border-transparent text-muted-foreground');
	const chip = (on: boolean) => 'rounded-md px-3 py-1 text-sm ' + (on ? 'bg-background font-medium shadow-sm' : 'text-muted-foreground');
	const csv = $derived(`/api/v2/workspaces/${slug}/ai/usage/export.csv?scope=${scope}&days=${days}`);
</script>

<svelte:head><title>{m.aia_title()}</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-2xl space-y-5 p-6">
		<div>
			<h1 class="text-lg font-semibold">{m.aia_title()}</h1>
			<p class="mt-1 text-sm text-muted-foreground">{m.aia_hint()}</p>
		</div>
		<div class="flex gap-1 border-b" role="tablist">
			<button role="tab" aria-selected={scope === 'me'} class={tab(scope === 'me')} onclick={() => ((scope = 'me'), (by = 'features'))}>{m.aia_personal()}</button>
			{#if staff}<button role="tab" aria-selected={scope === 'workspace'} class={tab(scope === 'workspace')} onclick={() => (scope = 'workspace')}>{m.aia_workspace()}</button>{/if}
		</div>
		<div class="space-y-3">
			<h2 class="text-sm font-medium">{m.aia_breakdown()}</h2>
			<div class="flex items-center gap-2">
				<div class="flex gap-0.5 rounded-lg bg-muted p-0.5" role="group" aria-label={m.aia_breakdown()}>
					{#if scope === 'workspace'}<button class={chip(by === 'users')} aria-pressed={by === 'users'} onclick={() => (by = 'users')}>{m.aia_users()}</button>{/if}
					<button class={chip(by === 'agents')} aria-pressed={by === 'agents'} onclick={() => (by = 'agents')}>{m.aia_agents()}</button>
					<button class={chip(by === 'features')} aria-pressed={by === 'features'} onclick={() => (by = 'features')}>{m.aia_features()}</button>
				</div>
				<span class="ml-auto text-xs text-muted-foreground">{m.aia_last({ days })}</span>
				<a class="h-8 rounded-md border px-3 text-sm leading-8 hover:bg-foreground/[.04]" href={csv} download data-testid="analytics-export">{m.aia_export()}</a>
			</div>
			{#if rows.length === 0}
				<div class="rounded-lg border p-10 text-center"><p class="text-sm font-medium">{m.aia_none()}</p><p class="mt-1 text-sm text-muted-foreground">{m.aia_none_hint()}</p></div>
			{:else}
				<table class="w-full overflow-hidden rounded-lg border text-sm" data-testid="analytics-table">
					<thead class="bg-muted/50 text-left text-xs text-muted-foreground"><tr><th class="px-4 py-2 font-medium">{m.aia_col_name()}</th><th class="px-4 py-2 text-right font-medium">{m.aia_col_count()}</th></tr></thead>
					<tbody>{#each rows as r (r.name)}<tr class="border-t"><td class="px-4 py-2">{r.name}</td><td class="px-4 py-2 text-right tabular-nums">{r.count}</td></tr>{/each}</tbody>
				</table>
			{/if}
		</div>
	</div>
</div>
