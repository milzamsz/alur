<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { onLive, debounced } from '#lib/live.svelte';
	import { formatDate, priorityLabel } from '#lib/priority';
	import type { components } from '#lib/api/schema';

	type Queue = components['schemas']['ProjectAttention'];
	type Entry = components['schemas']['AttentionItem'];
	// The "Needs attention" section of a project overview: five plain rules over the open work items, ten per group.
	let { slug, ref }: { slug: string; ref: string } = $props();

	let data = $state<Queue | null>(null);
	let failed = $state('');

	async function load() {
		try {
			data = await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/attention', { params: { path: { ws: slug, ref } } }));
			failed = '';
		} catch (e) {
			failed = errorText(e, m.att_error());
		}
	}
	$effect(() => {
		void `${slug}/${ref}`;
		load();
	});
	const soon = debounced(load);
	$effect(() => onLive((e) => (/^(work_item|state)\./.test(e.type) || e.type === 'resync') && soon()));

	const groups = $derived(
		data
			? ([
					{ key: 'blocked', label: m.att_blocked(), hint: m.att_blocked_hint(), g: data.blocked },
					{ key: 'urgent', label: m.att_urgent(), hint: m.att_urgent_hint(), g: data.urgent },
					{ key: 'overdue', label: m.att_overdue(), hint: m.att_overdue_hint(), g: data.overdue },
					{ key: 'stale', label: m.att_stale(), hint: m.att_stale_hint(), g: data.stale },
					{ key: 'unassigned_started', label: m.att_unassigned_started(), hint: m.att_unassigned_started_hint(), g: data.unassigned_started }
				] as const)
			: []
	);
	const total = $derived(groups.reduce((n, x) => n + x.g.total, 0));
	const href = (e: Entry) => `/app/${slug}/projects/${ref}/work-items?peek=${e.sequence}`;
	const detail = (key: string, e: Entry) =>
		key === 'blocked' ? m.att_blocked_by({ ids: (e.blockers ?? []).join(', ') }) : key === 'overdue' && e.due_date ? m.att_due({ date: formatDate(e.due_date) }) : key === 'stale' ? m.att_updated({ date: formatDate(e.updated_at.slice(0, 10)) }) : e.state;
</script>

<section class="space-y-3" aria-labelledby="ov-attention" data-testid="ov-attention">
	<h2 id="ov-attention" class="text-sm font-medium">{m.att_title()}</h2>
	{#if failed}
		<p role="alert" class="text-sm">{failed}</p>
	{:else if !data}
		<p class="text-sm text-muted-foreground" role="status">{m.att_loading()}</p>
	{:else if total === 0}
		<p class="text-sm text-muted-foreground" data-testid="att-empty">{m.att_empty()}</p>
	{:else}
		<div class="grid gap-4 md:grid-cols-2">
			{#each groups.filter((x) => x.g.total > 0) as x (x.key)}
				<div class="rounded-lg border p-3" data-testid="att-{x.key}">
					<h3 class="flex items-baseline justify-between gap-2 text-sm font-medium">
						<span>{x.label}</span>
						<span class="tabular-nums text-muted-foreground" aria-label={m.att_count({ count: x.g.total })}>{x.g.total}</span>
					</h3>
					<p class="text-xs text-muted-foreground">{x.hint}</p>
					<ul class="mt-2 space-y-0.5">
						{#each x.g.items as e (e.id)}
							<li>
								<a class="flex items-center gap-2 rounded-md px-2 py-1 text-sm hover:bg-accent" href={href(e)}>
									<span class="w-20 shrink-0 text-xs text-muted-foreground">{e.identifier}</span>
									<span class="min-w-0 flex-1 truncate">{e.title}</span>
									{#if x.key === 'urgent'}<span class="shrink-0 text-xs text-muted-foreground">{priorityLabel[e.priority]}</span>{/if}
									<span class="max-w-40 shrink-0 truncate text-xs text-muted-foreground">{detail(x.key, e)}</span>
								</a>
							</li>
						{/each}
					</ul>
					{#if x.g.total > x.g.items.length}
						<p class="mt-1 px-2 text-xs text-muted-foreground">{m.att_more({ count: x.g.total - x.g.items.length })}</p>
					{/if}
				</div>
			{/each}
		</div>
	{/if}
</section>
