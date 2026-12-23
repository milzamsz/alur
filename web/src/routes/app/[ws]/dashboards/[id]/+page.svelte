<script lang="ts">
	import { confirmDialog } from '#lib/confirm.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { onLive, debounced } from '#lib/live.svelte';
	import { toast } from 'svelte-sonner';
	import Chart from '#lib/charts/chart.svelte';
	import { measures, slices, segments, kinds, measureLabel, sliceLabel, kindLabel, type Kind } from '#lib/charts/options';
	import type { components } from '#lib/api/schema';
	import XIcon from '@lucide/svelte/icons/x';

	type Dashboard = components['schemas']['Dashboard'];
	const slug = $derived(page.params.ws ?? '');
	const id = $derived(page.params.id ?? '');
	let dash = $state<Dashboard | null>(null);
	let failed = $state('');
	let title = $state('');
	let kind = $state<Kind>('bar');
	let measure = $state('count');
	let slice = $state('state_group');
	let segment = $state('');
	let formError = $state('');

	async function load() {
		try {
			dash = await ok(client.GET('/api/v2/workspaces/{ws}/dashboards/{id}', { params: { path: { ws: slug, id } } }));
			failed = '';
		} catch (e) {
			failed = errorText(e, m.dash_error());
		}
	}
	$effect(() => {
		void slug;
		void id;
		load();
	});
	const soon = debounced(load);
	$effect(() => onLive((e) => (/^(work_item|project)\./.test(e.type) || e.type === 'resync') && soon()));

	async function add(e: Event) {
		e.preventDefault();
		formError = '';
		if (!title.trim()) {
			formError = m.dash_title();
			return;
		}
		try {
			await ok(client.POST('/api/v2/workspaces/{ws}/dashboards/{id}/widgets', { params: { path: { ws: slug, id } }, body: { title, chart: kind, query: { measure, slice: slice || undefined, segment: segment && slice ? segment : undefined } } }));
			title = '';
			await load();
		} catch (err) {
			formError = errorText(err, m.dash_error_save());
		}
	}
	async function remove(w: Dashboard['widget_list'][number]) {
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/dashboards/{id}/widgets/{widget}', { params: { path: { ws: slug, id, widget: w.id } } }));
			await load();
		} catch (err) {
			toast.error(errorText(err, m.dash_error_save()));
		}
	}
	async function rename(e: Event) {
		const name = (e.currentTarget as HTMLInputElement).value;
		if (!dash || !name.trim() || name === dash.name) return;
		try {
			await ok(client.PATCH('/api/v2/workspaces/{ws}/dashboards/{id}', { params: { path: { ws: slug, id } }, body: { name } }));
			toast.success(m.dash_saved());
			await load();
		} catch (err) {
			toast.error(errorText(err, m.dash_error_save()));
		}
	}
	async function removeAll() {
		if (!dash || !(await confirmDialog({ title: m.dash_confirm_delete({ name: dash.name }), action: m.confirm_delete() }))) return;
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/dashboards/{id}', { params: { path: { ws: slug, id } } }));
			await goto(`/app/${slug}/dashboards`);
		} catch (err) {
			toast.error(errorText(err, m.dash_error_save()));
		}
	}
</script>

<svelte:head><title>{dash?.name ?? m.nav_dashboards()}</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-5xl space-y-6 p-6">
		<a class="text-sm text-muted-foreground hover:underline" href="/app/{slug}/dashboards">{m.dash_back()}</a>
		{#if failed}
			<p role="alert" class="text-sm">{failed}</p>
		{:else if dash}
			<div class="flex items-center gap-3">
				<input class="h-10 min-w-0 flex-1 rounded-md border border-transparent bg-transparent px-2 text-lg font-semibold hover:border-border focus:border-border" aria-label={m.dash_name()} value={dash.name} onchange={rename} maxlength="80" />
				<button class="text-sm text-destructive hover:underline" onclick={removeAll}>{m.dash_delete()}</button>
			</div>
			{#if dash.widget_list.length === 0}
				<p class="rounded-lg border border-dashed p-8 text-center text-sm text-muted-foreground">{m.dash_no_widgets()}</p>
			{:else}
				<ul class="grid gap-4 lg:grid-cols-2" data-testid="widgets">
					{#each dash.widget_list as w (w.id)}
						<li class="rounded-lg border bg-card p-4" aria-label={w.title}>
							<div class="mb-2 flex items-start justify-between gap-2">
								<h2 class="text-sm font-medium">{w.title}</h2>
								<button class="grid size-6 place-items-center rounded text-muted-foreground hover:bg-foreground/[.06]" aria-label={m.dash_remove({ title: w.title })} onclick={() => remove(w)}><XIcon class="size-3.5" /></button>
							</div>
							{#if w.result}
								<Chart result={w.result} kind={w.chart === 'donut' && w.result.segment ? 'bar' : w.chart} label={w.title} />
							{:else}
								<p class="text-sm text-muted-foreground">{m.dash_cannot({ why: w.error })}</p>
							{/if}
						</li>
					{/each}
				</ul>
			{/if}

			<form class="flex flex-wrap items-end gap-3 rounded-lg border p-3 text-sm" onsubmit={add} aria-label={m.dash_add()}>
				<label class="flex min-w-44 flex-1 flex-col gap-1"><span class="text-muted-foreground">{m.dash_title()}</span><input class="h-9 rounded-md border bg-background px-3" bind:value={title} maxlength="80" /></label>
				<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.an_measure()}</span><select class="h-9 rounded-md border bg-background px-2" bind:value={measure}>{#each measures as v}<option value={v}>{measureLabel(v)}</option>{/each}</select></label>
				<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.an_slice()}</span><select class="h-9 rounded-md border bg-background px-2" bind:value={slice}>{#each slices as v}<option value={v}>{sliceLabel(v)}</option>{/each}</select></label>
				<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.an_segment()}</span><select class="h-9 rounded-md border bg-background px-2" bind:value={segment}><option value="">{m.an_none()}</option>{#each segments as v}<option value={v}>{sliceLabel(v)}</option>{/each}</select></label>
				<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.an_chart()}</span><select class="h-9 rounded-md border bg-background px-2" bind:value={kind}>{#each kinds as v}<option value={v}>{kindLabel(v)}</option>{/each}</select></label>
				<button class="h-9 rounded-md bg-primary px-3 font-medium text-primary-foreground">{m.dash_add()}</button>
				{#if formError}<p role="alert" class="w-full text-destructive">{formError}</p>{/if}
			</form>
		{/if}
	</div>
</div>
