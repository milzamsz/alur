<script lang="ts">
	import Attention from '#lib/work-items/attention.svelte';
	import ListSkeleton from '#lib/components/list-skeleton.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { onLive, debounced } from '#lib/live.svelte';
	import { priorities } from '#lib/types';
	import { priorityLabel } from '#lib/priority';
	import { initials } from '#lib/people';
	import { formatDuration } from '#lib/duration';
	import { workspace } from '#lib/workspace.svelte';
	import type { components } from '#lib/api/schema';

	type Overview = components['schemas']['ProjectOverview'];
	const slug = $derived(page.params.ws ?? '');
	const ref = $derived(page.params.ref ?? '');
	const list = $derived(`/app/${slug}/projects/${ref}/work-items`);
	let data = $state<Overview | null>(null);
	let failed = $state('');
	let time = $state<components['schemas']['TimeReport'] | null>(null);
	const timeOn = $derived(!!workspace.projects.find((p) => p.identifier === ref.toUpperCase())?.features?.time);

	async function load() {
		try {
			data = await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/overview', { params: { path: { ws: slug, ref } } }));
			failed = '';
			time = timeOn ? await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/time', { params: { path: { ws: slug, ref } } })).catch(() => null) : null;
		} catch (e) {
			failed = errorText(e, m.ov_error());
		}
	}
	$effect(() => {
		void `${slug}/${ref}`;
		load();
	});
	const soon = debounced(load);
	$effect(() => onLive((e) => (/^(work_item|state)\./.test(e.type) || e.type === 'resync') && soon()));

	const total = $derived(data ? data.states.reduce((n, s) => n + s.items, 0) : 0);
	const maxPriority = $derived(data ? Math.max(1, ...Object.values(data.priorities)) : 1);
	const maxPerson = $derived(data ? Math.max(1, ...data.people.map((p) => p.open)) : 1);
	const pct = (n: number, of: number) => (of ? Math.round((n / of) * 100) : 0);
</script>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-5xl space-y-8 p-6">
		{#if failed}
			<p role="alert" class="text-sm">{failed}</p>
		{:else if !data}
			<ListSkeleton />
		{:else}
			<Attention {slug} {ref} />

			<section aria-label={m.ov_numbers()}>
				<ul class="grid grid-cols-2 gap-3 md:grid-cols-5" data-testid="ov-tiles">
					{#each [{ key: 'open', label: m.ov_open(), n: data.open, warn: false }, { key: 'overdue', label: m.ov_overdue(), n: data.overdue, warn: data.overdue > 0 }, { key: 'soon', label: m.ov_due_soon(), n: data.due_soon, warn: false }, { key: 'unassigned', label: m.ov_unassigned(), n: data.unassigned, warn: false }, { key: 'done', label: m.ov_done(), n: data.done, warn: false }] as t (t.key)}
						<li class="rounded-lg border p-4" data-testid="ov-{t.key}">
							<div class="text-2xl font-semibold tabular-nums {t.warn ? 'text-red-700 dark:text-red-400' : ''}">{t.n}</div>
							<div class="mt-1 text-sm text-muted-foreground">{t.label}</div>
						</li>
					{/each}
				</ul>
			</section>

			{#if data.estimate}
				<section class="rounded-lg border p-4" aria-labelledby="ov-points" data-testid="ov-points">
					<h2 id="ov-points" class="text-sm font-medium">{m.ov_points()}</h2>
					<p class="mt-1 text-2xl font-semibold tabular-nums">{data.estimate.open_points + data.estimate.done_points}</p>
					<p class="text-sm text-muted-foreground">{m.ov_points_detail({ open: data.estimate.open_points, done: data.estimate.done_points })}</p>
					{#if data.estimate.unsized > 0}<p class="mt-1 text-xs text-muted-foreground">{m.ov_unsized({ count: data.estimate.unsized })}</p>{/if}
				</section>
			{/if}

			{#if time}
				<section class="rounded-lg border p-4" aria-labelledby="ov-time" data-testid="ov-time">
					<h2 id="ov-time" class="text-sm font-medium">{m.ov_time()}</h2>
					<p class="mt-1 text-2xl font-semibold tabular-nums">{formatDuration(time.total_minutes)}</p>
					{#if time.people.length === 0}
						<p class="text-sm text-muted-foreground">{m.ov_time_none()}</p>
					{:else}
						<ul class="mt-2 space-y-1 text-sm">
							{#each time.people as p (p.user_id)}<li class="flex justify-between gap-3"><span class="truncate">{p.name}</span><span class="tabular-nums text-muted-foreground">{formatDuration(p.minutes)}</span></li>{/each}
						</ul>
					{/if}
				</section>
			{/if}

			<section class="space-y-3" aria-labelledby="ov-states">
				<h2 id="ov-states" class="text-sm font-medium">{m.ov_by_state()}</h2>
				{#if total === 0}
					<p class="text-sm text-muted-foreground">{m.ov_nothing()}</p>
				{:else}
					<div class="flex h-3 overflow-hidden rounded-full bg-muted" role="img" aria-label={m.ov_by_state()}>
						{#each data.states.filter((s) => s.items > 0) as s (s.id)}
							<span style="width:{pct(s.items, total)}%;background:{s.color || '#a1a1aa'}" title="{s.name}: {s.items}"></span>
						{/each}
					</div>
					<ul class="grid gap-1 sm:grid-cols-2">
						{#each data.states as s (s.id)}
							<li>
								<a class="flex items-center gap-2 rounded-md px-2 py-1.5 text-sm hover:bg-accent" href="{list}?state={s.id}">
									<span class="size-2.5 rounded-full" style="background:{s.color || '#a1a1aa'}"></span>
									<span class="flex-1">{s.name}</span>
									<span class="tabular-nums text-muted-foreground">{s.items}</span>
								</a>
							</li>
						{/each}
					</ul>
				{/if}
			</section>

			<div class="grid gap-8 md:grid-cols-2">
				<section class="space-y-3" aria-labelledby="ov-prio">
					<h2 id="ov-prio" class="text-sm font-medium">{m.ov_by_priority()}</h2>
					<ul class="space-y-1">
						{#each priorities as p (p)}
							<li>
								<a class="flex items-center gap-3 rounded-md px-2 py-1.5 text-sm hover:bg-accent" href="{list}?priority={p}">
									<span class="w-24 shrink-0">{priorityLabel[p]}</span>
									<span class="h-2 flex-1 overflow-hidden rounded-full bg-muted"><span class="block h-full rounded-full bg-primary/70" style="width:{pct(data.priorities[p] ?? 0, maxPriority)}%"></span></span>
									<span class="w-8 text-right tabular-nums text-muted-foreground">{data.priorities[p] ?? 0}</span>
								</a>
							</li>
						{/each}
					</ul>
				</section>

				<section class="space-y-3" aria-labelledby="ov-people">
					<h2 id="ov-people" class="text-sm font-medium">{m.ov_people()}</h2>
					{#if data.people.length === 0}
						<p class="text-sm text-muted-foreground">{m.ov_nobody()}</p>
					{:else}
						<ul class="space-y-1">
							{#each data.people as p (p.user_id)}
								<li>
									<a class="flex items-center gap-3 rounded-md px-2 py-1.5 text-sm hover:bg-accent" href="{list}?assignee={p.user_id}">
										<span class="grid size-6 shrink-0 place-items-center rounded-full bg-muted text-[10px] font-medium" aria-hidden="true">{initials(p.name)}</span>
										<span class="w-32 shrink-0 truncate">{p.name}</span>
										<span class="h-2 flex-1 overflow-hidden rounded-full bg-muted"><span class="block h-full rounded-full bg-primary/70" style="width:{pct(p.open, maxPerson)}%"></span></span>
										<span class="w-8 text-right tabular-nums text-muted-foreground">{p.open}</span>
									</a>
								</li>
							{/each}
						</ul>
					{/if}
				</section>
			</div>
		{/if}
	</div>
</div>

<svelte:head>
	<title>{m.title_overview()}</title>
</svelte:head>
