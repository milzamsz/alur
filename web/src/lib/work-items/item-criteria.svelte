<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { m } from '#lib/paraglide/messages.js';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { onLive, debounced } from '#lib/live.svelte';
	import type { components } from '#lib/api/schema';
	import ArrowUpIcon from '@lucide/svelte/icons/arrow-up';
	import ArrowDownIcon from '@lucide/svelte/icons/arrow-down';
	import XIcon from '@lucide/svelte/icons/x';

	type Criterion = components['schemas']['Criterion'];

	// The acceptance criteria of a work item: a checklist that says when it is done. It never blocks a change of state. Changes
	// show at once and are put back, with a message, when the server refuses them. Read-only without edit permission.
	let { slug, ref, seq, canEdit, changed }: { slug: string; ref: string; seq: number; canEdit: boolean; changed?: (total: number, done: number) => void } = $props();
	const path = $derived({ ws: slug, ref, seq });
	const MAX = 50;

	let list = $state<Criterion[]>([]);
	let loading = $state(true);
	let failed = $state(false);
	let draft = $state('');
	let editing = $state<string | null>(null);
	let editText = $state('');
	let pending = $state(0); // writes in flight: a reload from a live event would show stale rows, so it waits
	const done = $derived(list.filter((c) => c.done).length);
	const label = $derived(m.crit_count({ done, total: list.length }));

	function set(next: Criterion[]) {
		list = next;
		changed?.(next.length, next.filter((c) => c.done).length);
	}
	async function load() {
		if (pending > 0) return;
		try {
			list = (await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/criteria', { params: { path } }))).items;
			failed = false;
			changed?.(list.length, list.filter((c) => c.done).length);
		} catch (e) {
			failed = true;
			toast.error(errorText(e, m.crit_load_error()));
		} finally {
			loading = false;
		}
	}
	$effect(() => {
		void path;
		loading = true;
		editing = null;
		load();
	});
	const soon = debounced(load);
	$effect(() => onLive((e) => (e.type === 'work_item.updated' || e.type === 'resync') && soon()));

	// Runs a change: apply it to the screen, send it, and put the old list back (with a message) when it fails.
	async function change(next: Criterion[], send: () => Promise<Criterion[] | void>, fail: string) {
		const before = list;
		set(next);
		pending++;
		try {
			const fresh = await send();
			if (fresh) set(fresh);
		} catch (e) {
			set(before);
			toast.error(errorText(e, fail));
		} finally {
			pending--;
		}
	}

	const real = (c: Criterion) => !c.id.startsWith('tmp-');

	async function add(e: Event) {
		e.preventDefault();
		const text = draft.trim();
		if (!text || list.length >= MAX) return;
		draft = '';
		const tmp: Criterion = { id: 'tmp-' + crypto.randomUUID(), text, position: list.length, done: false, done_by: null, done_at: null, created_at: new Date().toISOString() };
		const before = list;
		set([...list, tmp]);
		pending++;
		try {
			const c = await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/criteria', { params: { path }, body: { text } }));
			set(list.map((x) => (x.id === tmp.id ? c : x)));
		} catch (err) {
			set(before);
			draft = text;
			toast.error(errorText(err, m.crit_save_error()));
		} finally {
			pending--;
		}
	}
	function toggle(c: Criterion) {
		if (!canEdit || !real(c)) return;
		const on = !c.done;
		return change(
			list.map((x) => (x.id === c.id ? { ...x, done: on } : x)),
			async () => {
				const r = await ok(client.PATCH('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/criteria/{id}', { params: { path: { ...path, id: c.id } }, body: { done: on } }));
				return list.map((x) => (x.id === r.id ? r : x));
			},
			m.crit_save_error()
		);
	}
	function startEdit(c: Criterion) {
		if (!canEdit || !real(c)) return;
		editing = c.id;
		editText = c.text;
	}
	function saveEdit(c: Criterion) {
		if (editing !== c.id) return;
		editing = null;
		const text = editText.trim();
		if (!text || text === c.text) return;
		return change(
			list.map((x) => (x.id === c.id ? { ...x, text } : x)),
			async () => {
				const r = await ok(client.PATCH('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/criteria/{id}', { params: { path: { ...path, id: c.id } }, body: { text } }));
				return list.map((x) => (x.id === r.id ? r : x));
			},
			m.crit_save_error()
		);
	}
	function remove(c: Criterion) {
		if (!real(c)) return;
		return change(
			list.filter((x) => x.id !== c.id),
			async () => {
				await ok(client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/criteria/{id}', { params: { path: { ...path, id: c.id } } }));
			},
			m.crit_delete_error()
		);
	}
	function move(i: number, by: -1 | 1) {
		const j = i + by;
		if (j < 0 || j >= list.length || list.some((c) => !real(c))) return;
		const next = [...list];
		[next[i], next[j]] = [next[j], next[i]];
		return change(
			next,
			async () => (await ok(client.PUT('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/criteria/order', { params: { path }, body: { ids: next.map((c) => c.id) } }))).items,
			m.crit_order_error()
		);
	}
</script>

<section class="space-y-2" aria-labelledby="crit-h" data-testid="item-criteria">
	<h3 id="crit-h" class="flex items-center gap-2 text-sm font-medium">
		{m.crit_title()}
		{#if list.length > 0}<span class="text-xs font-normal tabular-nums text-muted-foreground" aria-label={label} data-testid="criteria-count">{done}/{list.length}</span>{/if}
	</h3>
	{#if loading}
		<p class="text-sm text-muted-foreground" role="status">{m.common_loading()}</p>
	{:else if failed}
		<p class="text-sm text-red-700 dark:text-red-400" role="alert">{m.crit_load_error()} <button type="button" class="underline" onclick={load}>{m.wip_retry()}</button></p>
	{:else}
		{#if list.length === 0}
			<p class="text-sm text-muted-foreground" data-testid="criteria-empty">{m.crit_empty()}</p>
		{:else}
			<ul class="space-y-1" data-testid="criteria-list">
				{#each list as c, i (c.id)}
					<li class="group flex items-center gap-2 rounded-md border px-2 py-1.5 text-sm">
						<input type="checkbox" class="size-4 shrink-0" checked={c.done} disabled={!canEdit || !real(c)} aria-label={m.crit_check({ text: c.text })} onchange={() => toggle(c)} />
						{#if editing === c.id}
							<!-- svelte-ignore a11y_autofocus -->
							<input class="h-7 min-w-0 flex-1 rounded border bg-background px-1.5 text-sm" maxlength="500" aria-label={m.crit_edit()} autofocus bind:value={editText} onblur={() => saveEdit(c)} onkeydown={(e) => (e.key === 'Enter' ? saveEdit(c) : e.key === 'Escape' && (editing = null))} />
						{:else if canEdit}
							<button type="button" class="min-w-0 flex-1 break-words text-start {c.done ? 'text-muted-foreground line-through' : ''}" title={m.crit_edit()} onclick={() => startEdit(c)}>{c.text}</button>
						{:else}
							<span class="min-w-0 flex-1 break-words {c.done ? 'text-muted-foreground line-through' : ''}">{c.text}</span>
						{/if}
						{#if canEdit}
							<span class="flex shrink-0 items-center sm:opacity-0 sm:focus-within:opacity-100 sm:group-hover:opacity-100">
								<button type="button" class="rounded p-0.5 text-muted-foreground hover:bg-accent disabled:opacity-30" aria-label={m.crit_up({ text: c.text })} disabled={i === 0} onclick={() => move(i, -1)}><ArrowUpIcon class="size-3.5" aria-hidden="true" /></button>
								<button type="button" class="rounded p-0.5 text-muted-foreground hover:bg-accent disabled:opacity-30" aria-label={m.crit_down({ text: c.text })} disabled={i === list.length - 1} onclick={() => move(i, 1)}><ArrowDownIcon class="size-3.5" aria-hidden="true" /></button>
								<button type="button" class="rounded p-0.5 text-muted-foreground hover:bg-accent" aria-label={m.crit_delete({ text: c.text })} onclick={() => remove(c)}><XIcon class="size-3.5" aria-hidden="true" /></button>
							</span>
						{/if}
					</li>
				{/each}
			</ul>
		{/if}
		{#if canEdit}
			<form class="flex gap-2" onsubmit={add}>
				<input class="h-8 min-w-0 flex-1 rounded-md border bg-background px-2 text-sm" maxlength="500" placeholder={m.crit_add_ph()} aria-label={m.crit_add_ph()} disabled={list.length >= MAX} bind:value={draft} />
				<button class="h-8 rounded-md border px-3 text-sm hover:bg-accent disabled:opacity-50" disabled={!draft.trim() || list.length >= MAX}>{m.crit_add()}</button>
			</form>
			{#if list.length >= MAX}<p class="text-xs text-muted-foreground">{m.crit_max({ max: MAX })}</p>{/if}
		{/if}
	{/if}
</section>
