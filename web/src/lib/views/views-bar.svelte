<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { errorText } from '#lib/errors';
	import { ApiError, client, ok } from '#lib/api';
	import { Button } from '#lib/components/ui/button';
	import * as Dialog from '#lib/components/ui/dialog';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu';
	import { Input } from '#lib/components/ui/input';
	import { priorityLabel } from '#lib/priority';
	import { priorities, type Cycle, type State } from '#lib/types';
	import { filterKeys, readFilters, sameFilters, type Filters } from './filters';
	import BookmarkIcon from '@lucide/svelte/icons/bookmark';
	import XIcon from '@lucide/svelte/icons/x';
	import { toast } from 'svelte-sonner';
	import { createForm } from '#lib/forms/form.svelte';
	import FieldError from '#lib/forms/field-error.svelte';
	import { saveView } from '#lib/forms/schemas';
	import type { components } from '#lib/api/schema';

	type View = components['schemas']['View'];
	let {
		slug,
		ref,
		states,
		cycles,
		canShare,
		saved,
		layout,
		filters
	}: { slug: string; ref: string; states: State[]; cycles: Cycle[]; canShare: boolean; saved: boolean; layout: string; filters: Filters } = $props();

	let views = $state<View[]>([]);
	let open = $state(false);
	let name = $state('');
	let visibility = $state<'shared' | 'private'>('private');

	const params = $derived({ path: { ws: slug, ref } });
	const activeId = $derived(page.url.searchParams.get('view') ?? '');
	const active = $derived(views.find((v) => v.id === activeId));
	const dirty = $derived(!!active && (active.layout !== layout || !sameFilters(active.filters as Filters, filters)));
	const any = $derived(filterKeys.some((k) => filters[k]));

	async function loadViews() {
		try {
			views = (await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/views', { params }))).items;
		} catch {
			views = [];
		}
	}
	$effect(() => {
		void slug;
		void ref;
		if (saved) loadViews();
	});

	// The address holds the whole state of the list, so a link or a reload shows the same thing.
	function go(change: (q: URLSearchParams) => void, replace = true) {
		const q = new URLSearchParams(page.url.search);
		change(q);
		goto(q.size ? `?${q}` : page.url.pathname, { replace, reset: false });
	}
	function setFilter(key: string, value: string) {
		go((q) => (value ? q.set(key, value) : q.delete(key)));
	}
	function clear() {
		go((q) => {
			for (const k of filterKeys) q.delete(k);
			q.delete('view');
		});
	}
	function apply(v: View) {
		go((q) => {
			for (const k of filterKeys) q.delete(k);
			const f = v.filters as Filters;
			for (const k of filterKeys) if (f[k]) q.set(k, f[k]!);
			if (v.layout === 'list') q.delete('layout');
			else q.set('layout', v.layout);
			q.set('view', v.id);
		}, false);
	}

	const form = createForm({
		schema: saveView,
		values: () => ({ name, visibility }),
		fallback: m.views_error_save(),
		submit: async (v) => {
			const saved = await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/views', { params, body: { name: v.name, layout: layout as View['layout'], filters: filters as View['filters'], visibility: v.visibility } }));
			open = false;
			name = '';
			await loadViews();
			go((q) => q.set('view', saved.id));
			toast.success(m.views_saved({ name: saved.name }));
		}
	});
	async function update() {
		if (!active) return;
		try {
			await ok(client.PATCH('/api/v2/workspaces/{ws}/projects/{ref}/views/{id}', { params: { path: { ws: slug, ref, id: active.id } }, body: { layout: layout as View['layout'], filters: filters as View['filters'] } }));
			await loadViews();
			toast.success(m.views_updated({ name: active.name }));
		} catch (err) {
			toast.error(errorText(err, m.views_error_update()));
		}
	}
	async function remove() {
		if (!active) return;
		const gone = active.name;
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/views/{id}', { params: { path: { ws: slug, ref, id: active.id } } }));
			await loadViews();
			go((q) => q.delete('view'));
			toast.success(m.views_deleted({ name: gone }));
		} catch (err) {
			toast.error(errorText(err, m.views_error_delete()));
		}
	}
	const select = 'h-7 rounded-md border bg-background px-2 text-xs';
	// What is filtered, as chips that each take one filter away.
	const chips = $derived(
		filterKeys
			.filter((k) => filters[k])
			.map((k) => ({
				key: k,
				label:
					k === 'q' ? `“${filters.q}”` : k === 'state' ? (states.find((x) => x.id === filters.state)?.name ?? '') : k === 'priority' ? priorityLabel[filters.priority as (typeof priorities)[number]] : k === 'cycle' ? (cycles.find((x) => x.id === filters.cycle)?.name ?? '') : m.views_assigned_me()
			}))
			.filter((c) => c.label)
	);
</script>

<div class="flex flex-wrap items-center gap-2 border-b px-4 py-2 text-xs max-md:flex-nowrap max-md:overflow-x-auto [&>*]:max-md:shrink-0" role="search" aria-label={m.views_filters()}>
	<Input class="h-7 w-44 text-xs" type="search" placeholder={m.views_filter_title()} aria-label={m.views_filter_title()} value={filters.q ?? ''} oninput={(e) => setFilter('q', e.currentTarget.value)} />
	<select class={select} aria-label={m.views_filter_state()} value={filters.state ?? ''} onchange={(e) => setFilter('state', e.currentTarget.value)}>
		<option value="">{m.views_any_state()}</option>
		{#each states as s (s.id)}<option value={s.id}>{s.name}</option>{/each}
	</select>
	<select class={select} aria-label={m.views_filter_priority()} value={filters.priority ?? ''} onchange={(e) => setFilter('priority', e.currentTarget.value)}>
		<option value="">{m.views_any_priority()}</option>
		{#each priorities as p (p)}<option value={p}>{priorityLabel[p]}</option>{/each}
	</select>
	{#if cycles.length}
		<select class={select} aria-label={m.views_filter_cycle()} value={filters.cycle ?? ''} onchange={(e) => setFilter('cycle', e.currentTarget.value)}>
			<option value="">{m.views_any_cycle()}</option>
			{#each cycles as c (c.id)}<option value={c.id}>{c.name}</option>{/each}
		</select>
	{/if}
	<button class="h-7 rounded-md border px-2 {filters.assignee === 'me' ? 'bg-accent' : 'text-muted-foreground hover:bg-accent/60'}" aria-pressed={filters.assignee === 'me'} onclick={() => setFilter('assignee', filters.assignee === 'me' ? '' : 'me')}>{m.views_assigned_me()}</button>
	{#if any}
		<button class="flex h-7 items-center gap-1 rounded-md px-2 text-muted-foreground hover:bg-accent/60" onclick={clear}><XIcon class="size-3.5" /> {m.views_clear()}</button>
	{/if}

	{#if saved}
	<div class="ml-auto">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger class="flex h-7 items-center gap-1.5 rounded-md border px-2" aria-label={active ? (dirty ? m.views_menu_changed({ name: active.name }) : m.views_menu_named({ name: active.name })) : m.views_menu()} data-testid="views-menu">
				<BookmarkIcon class="size-3.5" />
				{active ? active.name : m.views_menu()}{dirty ? m.views_changed() : ''}
			</DropdownMenu.Trigger>
			<DropdownMenu.Content align="end" class="w-60">
				{#each views as v (v.id)}
					<DropdownMenu.Item onclick={() => apply(v)} data-testid="view-{v.name}">
						<span class="flex-1 truncate">{v.name}</span>
						<span class="text-muted-foreground">{v.visibility === 'private' ? m.common_private() : ''}</span>
					</DropdownMenu.Item>
				{:else}
					<p class="px-2 py-1.5 text-muted-foreground">{m.views_none()}</p>
				{/each}
				<DropdownMenu.Separator />
				<DropdownMenu.Item onclick={() => ((open = true), form.clear(), (visibility = 'private'))}>{m.views_save_as()}</DropdownMenu.Item>
				{#if active?.mine}
					{#if dirty}<DropdownMenu.Item onclick={update}>{m.views_update({ name: active.name })}</DropdownMenu.Item>{/if}
					<DropdownMenu.Item class="text-red-700 dark:text-red-400" onclick={remove}>{m.views_delete({ name: active.name })}</DropdownMenu.Item>
				{/if}
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
	{/if}
</div>

{#if chips.length}
	<ul class="flex flex-wrap items-center gap-1.5 border-b px-4 py-1.5 text-xs" data-testid="filter-chips" aria-label={m.views_active_filters()}>
		{#each chips as c (c.key)}
			<li class="flex items-center gap-1 rounded-full border bg-accent/50 py-0.5 pl-2.5 pr-1"><span class="max-w-40 truncate">{c.label}</span><button type="button" class="grid size-4 place-items-center rounded-full hover:bg-foreground/10" aria-label={m.views_remove_filter({ name: c.label })} onclick={() => setFilter(c.key, '')}><XIcon class="size-3" /></button></li>
		{/each}
	</ul>
{/if}

<Dialog.Root bind:open>
	<Dialog.Content class="max-w-md">
		<Dialog.Title>{m.views_dialog_title()}</Dialog.Title>
		<Dialog.Description class="text-sm text-muted-foreground">{m.views_dialog_description()}</Dialog.Description>
		<form class="space-y-3" onsubmit={form.submit} novalidate>
			<div>
				<Input {...form.field('name')} placeholder={m.views_name()} aria-label={m.views_name()} maxlength={80} bind:value={name} />
				<FieldError name="name" error={form.errors.name} />
			</div>
			<select class="h-9 w-full rounded-md border bg-background px-2 text-sm" name="visibility" aria-label={m.views_who()} bind:value={visibility}>
				<option value="private">{m.views_only_me()}</option>
				{#if canShare}<option value="shared">{m.views_everyone()}</option>{/if}
			</select>
			{#if form.formError && !form.errors.name}<p class="text-sm text-destructive" role="alert">{form.formError}</p>{/if}
			<div class="flex justify-end"><Button type="submit" aria-busy={form.busy} disabled={form.busy}>{m.views_save()}</Button></div>
		</form>
	</Dialog.Content>
</Dialog.Root>
