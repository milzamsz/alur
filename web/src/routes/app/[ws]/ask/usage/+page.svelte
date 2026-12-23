<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { client, ok } from '#lib/api';
	import { session } from '#lib/session.svelte';
	import type { components } from '#lib/api/schema';

	const slug = $derived(page.params.ws ?? '');
	const staff = $derived(['owner', 'admin'].includes(session.workspaces.find((w) => w.slug === slug)?.role ?? ''));
	let scope = $state<'me' | 'workspace'>('me');
	let data = $state<components['schemas']['AiUsage'] | null>(null);
	const days = 30;
	$effect(() => {
		const s = scope;
		ok(client.GET('/api/v2/workspaces/{ws}/ai/usage', { params: { path: { ws: slug }, query: { scope: s, days } } }))
			.then((r) => (data = r))
			.catch(() => (data = null));
	});
	// The last `days` days ending today, with the count of each (none where nothing was asked).
	const series = $derived.by(() => {
		const counts = new Map((data?.days ?? []).map((d) => [d.day, d.count]));
		const out: { day: string; count: number }[] = [];
		const today = new Date();
		for (let i = days - 1; i >= 0; i--) {
			const d = new Date(Date.UTC(today.getUTCFullYear(), today.getUTCMonth(), today.getUTCDate() - i));
			const day = d.toISOString().slice(0, 10);
			out.push({ day, count: counts.get(day) ?? 0 });
		}
		return out;
	});
	const peak = $derived(Math.max(1, ...(data?.days.map((d) => d.count) ?? [1])));
	const kinds = $derived([
		{ k: 'ask', label: m.aiw_kind_ask() },
		{ k: 'summary', label: m.aiw_kind_summary() },
		{ k: 'suggest', label: m.aiw_kind_suggest() }
	]);
	const tab = (on: boolean) => 'border-b-2 px-3 py-2 text-sm ' + (on ? 'border-foreground font-medium' : 'border-transparent text-muted-foreground');
</script>

<svelte:head><title>{m.aiw_usage()}</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-2xl space-y-5 p-6">
		<div>
			<h1 class="text-lg font-semibold">{m.aiw_usage()}</h1>
			<p class="mt-1 text-sm text-muted-foreground">{m.aiw_usage_hint()}</p>
		</div>
		<div class="flex gap-1 border-b" role="tablist">
			<button role="tab" aria-selected={scope === 'me'} class={tab(scope === 'me')} onclick={() => (scope = 'me')}>{m.aiw_my_usage()}</button>
			{#if staff}<button role="tab" aria-selected={scope === 'workspace'} class={tab(scope === 'workspace')} onclick={() => (scope = 'workspace')}>{m.aiw_ws_usage()}</button>{/if}
		</div>
		{#if data}
			<div class="rounded-lg border p-4" data-testid="usage-total">
				<div class="text-2xl font-semibold">{data.total}</div>
				<div class="text-sm text-muted-foreground">{m.aiw_total({ count: data.total, days })}</div>
				<ul class="mt-3 flex flex-wrap gap-x-5 gap-y-1 text-sm">{#each kinds as x (x.k)}<li>{x.label}: <strong>{data.kinds[x.k] ?? 0}</strong></li>{/each}</ul>
			</div>
			<div class="rounded-lg border p-4">
				<h2 class="mb-3 text-sm font-medium">{m.aiw_per_day()}</h2>
				{#if data.days.length === 0}<p class="text-sm text-muted-foreground">{m.aiw_nothing_yet()}</p>{:else}
					<!-- Every one of the days is drawn, the quiet ones too, so the time axis can be trusted. -->
					<ul class="flex h-28 items-end gap-0.5" data-testid="usage-days">
						{#each series as d (d.day)}
							<li class="flex h-full min-w-0 flex-1 flex-col justify-end" title={m.aiw_count_on({ count: d.count, day: d.day })}>
								<span class="block w-full rounded-t {d.count ? 'bg-foreground/70' : 'bg-foreground/10'}" style="height: {d.count ? Math.max(4, (d.count / peak) * 100) : 2}%" aria-hidden="true"></span>
								<span class="sr-only">{d.day}: {d.count}</span>
							</li>
						{/each}
					</ul>
					<div class="mt-1 flex justify-between text-[10px] tabular-nums text-muted-foreground" aria-hidden="true"><span>{series[0].day}</span><span>{series[series.length - 1].day}</span></div>
				{/if}
			</div>
		{/if}
	</div>
</div>
