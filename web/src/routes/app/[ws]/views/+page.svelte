<script lang="ts">
	import { confirmDialog } from '#lib/confirm.svelte';
	import EmptyStep from '#lib/components/app/empty-step.svelte';
	import ListSkeleton from '#lib/components/list-skeleton.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { workspace } from '#lib/workspace.svelte';
	import { priorities } from '#lib/types';
	import PriorityIcon from '#lib/priority-icon.svelte';
	import { priorityClass, priorityLabel, formatDate } from '#lib/priority';
	import { onLive, debounced } from '#lib/live.svelte';
	import { toast } from 'svelte-sonner';
	import type { components } from '#lib/api/schema';

	type Item = components['schemas']['AcrossWorkItem'];
	type View = components['schemas']['WorkspaceView'];
	type Filters = components['schemas']['WorkspaceViewFilters'];

	const slug = $derived(page.params.ws ?? '');
	const groups = ['backlog', 'unstarted', 'started', 'completed', 'cancelled'] as const;
	const groupLabel = (g: string) => ({ backlog: m.state_group_backlog(), unstarted: m.state_group_unstarted(), started: m.state_group_started(), completed: m.state_group_completed(), cancelled: m.state_group_cancelled() })[g] ?? g;

	// The filters live in the address, so a page can be shared as it is; a saved view is a name for a set of them.
	const keys = ['state_group', 'priority', 'assignee', 'project', 'q'] as const;
	const filters = $derived<Filters>(Object.fromEntries(keys.flatMap((k) => (page.url.searchParams.get(k) ? [[k, page.url.searchParams.get(k)!]] : []))) as Filters);
	const viewId = $derived(page.url.searchParams.get('view') ?? '');

	let items = $state<Item[]>([]);
	let views = $state<View[]>([]);
	let loading = $state(true);
	let failed = $state('');
	let saving = $state(false);
	let name = $state('');
	let nameField = $state<HTMLInputElement>();
	let onlyMe = $state(false);
	let draftQ = $state('');

	const current = $derived(views.find((v) => v.id === viewId));
	const same = (a: Filters, b: Filters) => keys.every((k) => (a[k] ?? '') === (b[k] ?? ''));
	const changed = $derived(!!current && !same(current.filters, filters));

	function setFilters(next: Filters, view = viewId) {
		const q = new URLSearchParams();
		for (const k of keys) if (next[k]) q.set(k, next[k]!);
		if (view) q.set('view', view);
		goto(q.size ? `?${q}` : page.url.pathname, { replaceState: true });
	}
	const set = (k: (typeof keys)[number], v: string) => setFilters({ ...filters, [k]: v || undefined });
	$effect(() => {
		draftQ = filters.q ?? '';
	});

	async function load() {
		try {
			const r = await ok(client.GET('/api/v2/workspaces/{ws}/work-items', { params: { path: { ws: slug }, query: filters } }));
			items = r.items;
			failed = '';
		} catch (e) {
			failed = errorText(e, m.wv_error());
		} finally {
			loading = false;
		}
	}
	$effect(() => {
		void JSON.stringify(filters);
		void slug;
		load();
	});
	async function loadViews() {
		try {
			views = (await ok(client.GET('/api/v2/workspaces/{ws}/views', { params: { path: { ws: slug } } }))).items;
		} catch {
			views = [];
		}
	}
	$effect(() => {
		void slug;
		loadViews();
	});
	const soon = debounced(load);
	$effect(() => onLive((e) => (/^(work_item|project)\./.test(e.type) || e.type === 'resync') && soon()));

	function openView(v: View | null) {
		setFilters(v ? v.filters : {}, v?.id ?? '');
	}
	async function save(e: Event) {
		e.preventDefault();
		if (!name.trim() || saving) return;
		saving = true;
		try {
			const v = await ok(client.POST('/api/v2/workspaces/{ws}/views', { params: { path: { ws: slug } }, body: { name, filters, visibility: onlyMe ? 'private' : 'shared' } }));
			name = '';
			await loadViews();
			setFilters(v.filters, v.id);
			toast.success(m.wv_saved());
		} catch (err) {
			toast.error(errorText(err, m.wv_error_save()));
		} finally {
			saving = false;
		}
	}
	async function update() {
		if (!current) return;
		try {
			await ok(client.PATCH('/api/v2/workspaces/{ws}/views/{id}', { params: { path: { ws: slug, id: current.id } }, body: { filters } }));
			await loadViews();
			toast.success(m.wv_updated());
		} catch (err) {
			toast.error(errorText(err, m.wv_error_save()));
		}
	}
	async function remove() {
		if (!current || !(await confirmDialog({ title: m.wv_confirm_delete({ name: current.name }), action: m.confirm_delete() }))) return;
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/views/{id}', { params: { path: { ws: slug, id: current.id } } }));
			await loadViews();
			openView(null);
			toast.success(m.wv_deleted());
		} catch (err) {
			toast.error(errorText(err, m.wv_error_save()));
		}
	}
	const hasFilters = $derived(keys.some((k) => !!filters[k]));
	const control = 'h-8 rounded-md border bg-background px-2 text-sm';
</script>

<div class="flex h-full flex-col">
	<header class="flex h-12 shrink-0 items-center gap-3 border-b px-4 text-sm">
		<h1 class="font-medium">{m.wv_title()}</h1>
		<span class="rounded bg-muted px-1.5 text-xs text-muted-foreground" data-testid="wv-count">{items.length}</span>
		<span class="truncate text-xs text-muted-foreground max-md:hidden">{m.wv_hint()}</span>
	</header>

	<div class="flex min-h-0 flex-1">
		<nav class="hidden w-56 shrink-0 overflow-y-auto border-r p-3 md:block" aria-label={m.wv_views()}>
			<button class="mb-1 flex w-full items-center rounded-md px-2 py-1.5 text-left text-sm hover:bg-foreground/5 {!viewId && !hasFilters ? 'bg-foreground/[.07] font-medium' : ''}" onclick={() => openView(null)}>{m.wv_all()}</button>
			<h2 class="mt-3 px-2 text-xs font-medium text-muted-foreground">{m.wv_views()}</h2>
			<ul class="mt-1 space-y-0.5" data-testid="wv-views">
				{#each views as v (v.id)}
					<li>
						<button class="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-sm hover:bg-foreground/5 {viewId === v.id ? 'bg-foreground/[.07] font-medium' : ''}" aria-current={viewId === v.id ? 'true' : undefined} onclick={() => openView(v)}>
							<span class="min-w-0 flex-1 truncate">{v.name}</span>
							<span class="text-[10px] text-muted-foreground">{v.visibility === 'private' ? m.wv_private_tag() : m.wv_shared_tag()}</span>
						</button>
					</li>
				{:else}
					<li><EmptyStep text={m.wv_no_views()} label={m.wv_first()} onclick={() => nameField?.focus()} /></li>
				{/each}
			</ul>
		</nav>

		<div class="flex min-w-0 flex-1 flex-col">
			<div class="flex flex-wrap items-center gap-2 border-b px-4 py-2">
				<select class={control} aria-label={m.wv_state()} value={filters.state_group ?? ''} onchange={(e) => set('state_group', e.currentTarget.value)}>
					<option value="">{m.wv_any_state()}</option>
					{#each groups as g (g)}<option value={g}>{groupLabel(g)}</option>{/each}
				</select>
				<select class={control} aria-label={m.wv_priority()} value={filters.priority ?? ''} onchange={(e) => set('priority', e.currentTarget.value)}>
					<option value="">{m.wv_any_priority()}</option>
					{#each priorities as p (p)}<option value={p}>{priorityLabel[p]}</option>{/each}
				</select>
				<select class={control} aria-label={m.wv_assignee()} value={filters.assignee ?? ''} onchange={(e) => set('assignee', e.currentTarget.value)}>
					<option value="">{m.wv_anyone()}</option>
					<option value="me">{m.wv_me()}</option>
				</select>
				<select class={control} aria-label={m.wv_project()} value={filters.project ?? ''} onchange={(e) => set('project', e.currentTarget.value)}>
					<option value="">{m.wv_any_project()}</option>
					{#each workspace.projects as p (p.id)}<option value={p.identifier}>{p.name}</option>{/each}
				</select>
				<input class="{control} w-44" type="search" aria-label={m.wv_search()} placeholder={m.wv_search()} bind:value={draftQ} onchange={() => set('q', draftQ.trim())} onkeydown={(e) => e.key === 'Enter' && set('q', draftQ.trim())} />
				<span class="ml-auto flex items-center gap-2">
					{#if current && changed}<button class="h-8 rounded-md border px-3 text-sm hover:bg-foreground/5" onclick={update}>{m.wv_update()}</button>{/if}
					{#if current}<button class="h-8 rounded-md px-2 text-sm text-muted-foreground hover:text-destructive" onclick={remove}>{m.wv_delete()}</button>{/if}
				</span>
			</div>
			{#if !current}
				<form class="flex flex-wrap items-center gap-2 border-b px-4 py-2 text-sm" onsubmit={save} aria-label={m.wv_save()}>
					<input bind:this={nameField} class="{control} w-48" aria-label={m.wv_name()} placeholder={m.wv_name()} maxlength="80" bind:value={name} />
					<label class="flex items-center gap-1.5 text-xs"><input type="checkbox" bind:checked={onlyMe} /> {m.wv_private()}</label>
					<button class="h-8 rounded-md border px-3 text-sm hover:bg-foreground/5 disabled:opacity-50" disabled={saving || !name.trim()}>{m.wv_save_do()}</button>
				</form>
			{/if}

			<div class="min-h-0 flex-1 overflow-y-auto">
				{#if loading}
					<ListSkeleton />
				{:else if failed}
					<p class="p-6 text-sm" role="alert">{failed}</p>
				{:else if items.length === 0}
					<p class="p-10 text-center text-sm text-muted-foreground">{m.wv_none()}</p>
				{:else}
					<ul data-testid="wv-items">
						{#each items as it (it.project + it.sequence)}
							<li class="border-b">
								<a class="flex items-center gap-3 px-4 py-2.5 text-sm hover:bg-foreground/5" href="/app/{slug}/projects/{it.project}/work-items?peek={it.sequence}">
									<span class="w-24 shrink-0 text-xs text-muted-foreground">{it.identifier}</span>
									<span class="min-w-0 flex-1 truncate font-medium">{it.title}</span>
									<span class="hidden text-xs text-muted-foreground md:inline">{it.project_name}</span>
									<span class="hidden text-xs md:inline">{it.state}</span>
									<span class="inline-flex items-center gap-1 text-xs {priorityClass[it.priority]}"><PriorityIcon priority={it.priority} class="size-3.5" />{priorityLabel[it.priority]}</span>
									{#if it.due_date}<span class="hidden text-xs text-muted-foreground md:inline">{formatDate(it.due_date)}</span>{/if}
								</a>
							</li>
						{/each}
					</ul>
				{/if}
			</div>
		</div>
	</div>
</div>

<svelte:head>
	<title>{m.wv_title()} · Alur</title>
</svelte:head>
