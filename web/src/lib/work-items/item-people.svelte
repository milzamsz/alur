<script lang="ts">
	import XIcon from '@lucide/svelte/icons/x';
	import SubProgress from '#lib/work-items/sub-progress.svelte';
	import MultiPick from '#lib/pickers/multi-pick.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import type { Member, WorkItem, WorkItemUpdate } from '#lib/types';
	import type { components } from '#lib/api/schema';
	import { workspace } from '#lib/workspace.svelte';
	import { toast } from 'svelte-sonner';

	let {
		slug,
		ref,
		item,
		items,
		canEdit,
		update,
		open,
		created,
		moved,
		part = 'all'
	}: {
		slug: string;
		ref: string;
		item: WorkItem;
		items: WorkItem[];
		canEdit: boolean;
		update: (item: WorkItem, changes: WorkItemUpdate, local?: Record<string, unknown>) => Promise<void>;
		open: (item: WorkItem) => void;
		created: (item: WorkItem) => void;
		moved: (result: components['schemas']['MoveResult']) => void;
		// 'assignees' is the people section alone, 'rest' everything else: a wide item shows the first in its properties sidebar.
		part?: 'all' | 'assignees' | 'rest';
	} = $props();

	let members = $state<Member[]>([]);
	let title = $state('');
	let busy = $state(false);
	let target = $state('');
	let withKids = $state(false);
	const others = $derived(workspace.projects.filter((p) => p.identifier !== ref.toUpperCase() && !p.archived));
	const parent = $derived(items.find((i) => i.id === item.parent_id));
	const children = $derived(items.filter((i) => i.parent_id === item.id));

	$effect(() => {
		let gone = false;
		ok(client.GET('/api/v2/workspaces/{ws}/members', { params: { path: { ws: slug } } }))
			.then((r) => !gone && (members = r.items))
			.catch(() => !gone && (members = [])); // guests do not see the list
		return () => (gone = true);
	});

	async function move() {
		if (!target || busy) return;
		busy = true;
		try {
			const r = await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/move', { params: { path: { ws: slug, ref, seq: item.sequence } }, body: { project: target, include_sub_items: withKids } }));
			moved(r);
			target = '';
			withKids = false;
		} catch (e) {
			toast.error(errorText(e, m.move_error()));
		} finally {
			busy = false;
		}
	}
	async function addChild() {
		const t = title.trim();
		if (!t || busy) return;
		busy = true;
		try {
			const c = await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/work-items', { params: { path: { ws: slug, ref } }, body: { title: t, parent: item.sequence } }));
			created(c);
			title = '';
		} catch (e) {
			toast.error(errorText(e, m.wi_error_create()));
		} finally {
			busy = false;
		}
	}
</script>

{#if part !== 'rest'}
<section class="space-y-2" aria-labelledby="x-who" data-testid="item-assignees">
	<h3 id="x-who" class="text-sm font-medium">{m.people_title()}</h3>
	{#if members.length}
		<MultiPick options={members.map((person) => ({ id: person.user_id, label: person.name || person.email }))} selected={item.assignee_ids} disabled={!canEdit} label={m.people_title()} placeholder={m.cw_assign()} removeLabel={(name) => m.cw_remove({ name })} onchange={(ids) => update(item, { assignees: ids }, { assignee_ids: ids })} />
	{:else}
		<p class="text-xs text-muted-foreground">{m.people_count({ count: item.assignee_ids.length })}</p>
	{/if}
</section>

{/if}

{#if part !== 'assignees'}
<section class="space-y-2" aria-labelledby="x-tree" data-testid="item-tree">
	<h3 id="x-tree" class="text-sm font-medium">{m.tree_title()}</h3>
	<SubProgress {item} variant="bar" />
	{#if parent}
		<p class="flex items-center gap-2 text-sm">
			<span class="w-24 shrink-0 text-xs text-muted-foreground">{m.tree_parent()}</span>
			<button class="min-w-0 flex-1 truncate text-left hover:underline" onclick={() => open(parent)}><span class="text-xs text-muted-foreground">{parent.identifier}</span> {parent.title}</button>
			{#if canEdit}<button class="rounded px-1.5 text-xs text-muted-foreground hover:bg-accent" aria-label={m.tree_detach()} onclick={() => update(item, { parent: null }, { parent_id: null })}><XIcon class="size-3.5" aria-hidden="true" /></button>{/if}
		</p>
	{/if}
	<ul class="space-y-1">
		{#each children as c (c.id)}
			<li class="flex items-center gap-2 text-sm">
				<span class="w-24 shrink-0 text-xs text-muted-foreground">{c.identifier}</span>
				<button class="min-w-0 flex-1 truncate text-left hover:underline" onclick={() => open(c)}>{c.title}</button>
				{#if c.completed}<span class="text-xs text-muted-foreground">{m.tree_done()}</span>{/if}
			</li>
		{:else}
			<li class="text-xs text-muted-foreground">{m.tree_none()}</li>
		{/each}
	</ul>
	{#if canEdit}
		<form class="flex gap-2" onsubmit={(e) => (e.preventDefault(), addChild())}>
			<input class="h-8 flex-1 rounded-md border bg-transparent px-2 text-sm" aria-label={m.tree_new()} placeholder={m.tree_new()} maxlength="500" bind:value={title} />
			<button class="h-8 rounded-md border px-3 text-sm hover:bg-accent" disabled={busy || !title.trim()}>{m.tree_add()}</button>
		</form>
	{/if}
</section>

{#if canEdit && others.length}
	<!-- Moving is rare, so it waits behind its title instead of taking room above the activity. -->
	<details class="group space-y-2" data-testid="item-move">
		<summary class="cursor-pointer list-none text-sm font-medium text-muted-foreground hover:text-foreground">{m.move_title()}</summary>
		<form class="flex flex-wrap items-center gap-2" onsubmit={(e) => (e.preventDefault(), move())}>
			<select class="h-8 rounded-md border bg-background px-2 text-sm" aria-label={m.move_project()} bind:value={target}>
				<option value="">{m.move_choose()}</option>
				{#each others as p (p.id)}<option value={p.identifier}>{p.name} ({p.identifier})</option>{/each}
			</select>
			{#if children.length}
				<label class="flex items-center gap-1.5 text-xs"><input type="checkbox" bind:checked={withKids} /> {m.move_with_sub_items()}</label>
			{/if}
			<button class="h-8 rounded-md border px-3 text-sm hover:bg-accent" disabled={busy || !target}>{m.move_go()}</button>
		</form>
		<p class="text-xs text-muted-foreground">{m.move_note()}</p>
	</details>
{/if}
{/if}
