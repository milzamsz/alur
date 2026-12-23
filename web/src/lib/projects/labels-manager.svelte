<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { m } from '#lib/paraglide/messages.js';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { confirmDialog } from '#lib/confirm.svelte';
	import type { components } from '#lib/api/schema';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu';
	import TagIcon from '@lucide/svelte/icons/tag';
	import SearchIcon from '@lucide/svelte/icons/search';
	import EllipsisIcon from '@lucide/svelte/icons/ellipsis';
	import PencilIcon from '@lucide/svelte/icons/pencil';
	import TrashIcon from '@lucide/svelte/icons/trash-2';

	type Label = components['schemas']['Label'];
	let { slug, ref, canManage }: { slug: string; ref: string; canManage: boolean } = $props();

	const palette = ['#e11d48', '#f97316', '#f59e0b', '#eab308', '#84cc16', '#22c55e', '#14b8a6', '#06b6d4', '#3b82f6', '#6366f1', '#a855f7', '#ec4899', '#64748b'];
	let labels = $state<Label[]>([]);
	let query = $state('');
	// Being edited: a new label (id '') or an existing one
	let draft = $state<{ id: string; name: string; color: string } | null>(null);
	const path = $derived({ ws: slug, ref });
	const shown = $derived(query.trim() ? labels.filter((l) => l.name.toLowerCase().includes(query.trim().toLowerCase())) : labels);

	async function load() {
		try {
			labels = (await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/labels', { params: { path } }))).items;
		} catch {
			labels = [];
		}
	}
	$effect(() => {
		void ref;
		load();
	});

	async function save(e: Event) {
		e.preventDefault();
		const d = draft;
		if (!d || !d.name.trim()) return;
		const body = { name: d.name.trim(), color: d.color };
		try {
			if (d.id) await ok(client.PATCH('/api/v2/workspaces/{ws}/projects/{ref}/labels/{id}', { params: { path: { ...path, id: d.id } }, body }));
			else await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/labels', { params: { path }, body }));
			draft = null;
			await load();
		} catch (err) {
			toast.error(errorText(err, m.pl_error()));
		}
	}
	async function remove(l: Label) {
		if (!(await confirmDialog({ title: m.pl_confirm_delete({ name: l.name }), action: m.confirm_delete() }))) return;
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/labels/{id}', { params: { path: { ...path, id: l.id } } }));
			await load();
		} catch (err) {
			toast.error(errorText(err, m.pl_error()));
		}
	}
</script>

{#snippet form()}
	<form class="space-y-3 rounded-lg border bg-muted/30 p-3" onsubmit={save} data-testid="label-form">
		{#if draft}
			<div class="flex gap-2">
				<input class="h-9 min-w-0 flex-1 rounded-md border bg-background px-3 text-sm" aria-label={m.pl_name()} placeholder={m.pl_name()} maxlength="60" bind:value={draft.name} />
				<button class="h-9 rounded-md bg-primary px-3 text-sm text-primary-foreground disabled:opacity-50" disabled={!draft.name.trim()}>{m.pl_save()}</button>
				<button type="button" class="h-9 rounded-md px-3 text-sm hover:bg-foreground/5" onclick={() => (draft = null)}>{m.pl_cancel()}</button>
			</div>
			<div class="flex flex-wrap gap-1.5" role="group" aria-label={m.pl_color({ color: '' })}>
				{#each palette as c (c)}
					<button type="button" class="size-6 rounded-full ring-offset-2 ring-offset-background {draft.color === c ? 'ring-2 ring-foreground' : ''}" style:background={c} aria-label={m.pl_color({ color: c })} aria-pressed={draft.color === c} onclick={() => draft && (draft.color = c)}></button>
				{/each}
			</div>
		{/if}
	</form>
{/snippet}

<section aria-labelledby="labels">
	<h2 id="labels" class="text-sm font-medium">{m.labels_title()}</h2>
	<p class="mt-1 text-xs text-muted-foreground">{canManage ? m.pl_hint() : m.pl_admin_only()}</p>
	<div class="mt-4 flex items-center gap-3">
		<label class="relative block max-w-xs flex-1">
			<SearchIcon class="pointer-events-none absolute left-3 top-2.5 size-4 text-muted-foreground" aria-hidden="true" />
			<input class="h-9 w-full rounded-md border bg-background pl-9 pr-3 text-sm" placeholder={m.pl_search()} aria-label={m.pl_search()} bind:value={query} />
		</label>
		{#if canManage}<button class="ml-auto h-9 rounded-md bg-primary px-3 text-sm text-primary-foreground" onclick={() => (draft = { id: '', name: '', color: palette[8] })} data-testid="add-label">{m.labels_add()}</button>{/if}
	</div>
	<div class="mt-4 space-y-2">
		{#if draft && draft.id === ''}{@render form()}{/if}
		{#each shown as l (l.id)}
			{#if draft && draft.id === l.id}
				{@render form()}
			{:else}
				<div class="flex items-center gap-3 rounded-lg border bg-card px-3 py-2.5 text-sm" data-testid="label-row">
					<TagIcon class="size-4 shrink-0 fill-current" style="color:{l.color}" aria-hidden="true" />
					<span class="min-w-0 flex-1 truncate font-medium">{l.name}</span>
					{#if canManage}
						<DropdownMenu.Root>
							<DropdownMenu.Trigger class="grid size-7 place-items-center rounded-md text-muted-foreground hover:bg-foreground/[.06]" aria-label={m.pl_menu({ name: l.name })}><EllipsisIcon class="size-4" /></DropdownMenu.Trigger>
							<DropdownMenu.Content align="end" class="w-40">
								<DropdownMenu.Item onclick={() => (draft = { id: l.id, name: l.name, color: l.color })}><PencilIcon class="size-4" /> {m.pl_edit()}</DropdownMenu.Item>
								<DropdownMenu.Item class="text-destructive" onclick={() => remove(l)}><TrashIcon class="size-4" /> {m.pl_delete()}</DropdownMenu.Item>
							</DropdownMenu.Content>
						</DropdownMenu.Root>
					{/if}
				</div>
			{/if}
		{:else}
			<p class="rounded-lg border p-6 text-center text-sm text-muted-foreground">{labels.length === 0 ? m.labels_none() : m.pl_none_match()}</p>
		{/each}
	</div>
</section>
