<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { onLive, debounced } from '#lib/live.svelte';
	import Chart from '#lib/charts/chart.svelte';
	import { measures, slices, segments, kinds, measureLabel, sliceLabel, kindLabel, type Kind } from '#lib/charts/options';
	import type { components } from '#lib/api/schema';

	type Result = components['schemas']['AnalyticsResult'];
	type Project = components['schemas']['Project'];

	const slug = $derived(page.params.ws ?? '');

	let measure = $state('count');
	let slice = $state('state_group');
	let segment = $state('');
	let date = $state('created');
	let from = $state('');
	let to = $state('');
	let project = $state(page.url.searchParams.get('projects') ?? '');
	let kind = $state<Kind>('bar');
	let projects = $state<Project[]>([]);
	let result = $state<Result | null>(null);
	let failed = $state('');

	const timeMeasure = $derived(measure === 'cycle_time' || measure === 'lead_time' || measure === 'issue_age');
	const query = $derived({ measure, slice: slice || undefined, segment: segment && slice ? segment : undefined, date: !timeMeasure ? date : undefined, from: from || undefined, to: to || undefined, projects: project || undefined });
	// A line wants time on its axis, a donut one slice and no split; the page keeps the kind it can draw.
	const effectiveKind = $derived(kind === 'donut' && segment ? 'bar' : kind);

	let seq = 0;
	async function load() {
		const mine = ++seq;
		try {
			const r = await ok(client.GET('/api/v2/workspaces/{ws}/analytics', { params: { path: { ws: slug }, query: query as never } }));
			if (mine === seq) {
				result = r;
				failed = '';
			}
		} catch (e) {
			if (mine === seq) failed = errorText(e, m.an_error());
		}
	}
	$effect(() => {
		void JSON.stringify(query);
		void slug;
		load();
	});
	$effect(() => {
		ok(client.GET('/api/v2/workspaces/{ws}/projects', { params: { path: { ws: slug } } }))
			.then((r) => (projects = r.items))
			.catch(() => undefined);
	});
	const soon = debounced(load);
	$effect(() => onLive((e) => (/^(work_item|project)\./.test(e.type) || e.type === 'resync') && soon()));
	const csv = $derived(`/api/v2/workspaces/${slug}/work-items/export.csv${project ? `?projects=${encodeURIComponent(project)}` : ''}`);
	const stats = $derived(result?.rows.length === 1 ? result.rows[0].stats : undefined);
</script>

<svelte:head><title>{m.an_title()}</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-5xl space-y-5 p-6">
		<div class="flex items-center justify-between gap-3">
			<h1 class="text-lg font-semibold">{m.an_title()}</h1>
			<a class="rounded-md border px-3 py-1.5 text-sm hover:bg-foreground/[.04]" href={csv} download>{m.an_export()}</a>
		</div>

		<div class="flex flex-wrap items-end gap-3 text-sm" role="group" aria-label={m.an_title()}>
			<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.an_measure()}</span>
				<select class="h-9 rounded-md border bg-background px-2" bind:value={measure}>{#each measures as v}<option value={v}>{measureLabel(v)}</option>{/each}</select></label>
			<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.an_slice()}</span>
				<select class="h-9 rounded-md border bg-background px-2" bind:value={slice}>{#each slices as v}<option value={v}>{sliceLabel(v)}</option>{/each}</select></label>
			<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.an_segment()}</span>
				<select class="h-9 rounded-md border bg-background px-2" bind:value={segment}><option value="">{m.an_none()}</option>{#each segments as v}<option value={v}>{sliceLabel(v)}</option>{/each}</select></label>
			{#if !timeMeasure}
				<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.an_date()}</span>
					<select class="h-9 rounded-md border bg-background px-2" bind:value={date}><option value="created">{m.an_d_created()}</option><option value="completed">{m.an_d_completed()}</option></select></label>
			{/if}
			<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.an_from()}</span><input type="date" class="h-9 rounded-md border bg-background px-2" bind:value={from} /></label>
			<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.an_to()}</span><input type="date" class="h-9 rounded-md border bg-background px-2" bind:value={to} /></label>
			<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.an_project()}</span>
				<select class="h-9 rounded-md border bg-background px-2" bind:value={project}><option value="">{m.an_all_projects()}</option>{#each projects as p (p.id)}<option value={p.identifier}>{p.name}</option>{/each}</select></label>
			<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.an_chart()}</span>
				<select class="h-9 rounded-md border bg-background px-2" bind:value={kind}>{#each kinds as v}<option value={v}>{kindLabel(v)}</option>{/each}</select></label>
		</div>

		{#if failed}
			<p role="alert" class="text-sm">{failed}</p>
		{:else if result}
			<section class="rounded-lg border bg-card p-4" data-testid="analytics-chart">
				<h2 class="mb-3 text-sm font-medium">{[measureLabel(result.measure), result.slice ? sliceLabel(result.slice) : '', result.segment ? sliceLabel(result.segment) : ''].filter(Boolean).join(' · ')}</h2>
				<Chart {result} kind={effectiveKind} label={measureLabel(result.measure)} />
				{#if stats}<p class="mt-2 text-xs text-muted-foreground">{m.an_median({ days: stats.p50, mean: stats.mean, p95: stats.p95 })}</p>{/if}
			</section>
		{/if}
	</div>
</div>
