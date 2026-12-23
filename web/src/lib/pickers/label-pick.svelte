<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import SearchIcon from '@lucide/svelte/icons/search';
	import TagIcon from '@lucide/svelte/icons/tag';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu';

	// The labels of an item as a tag button: a menu with a search field, a check for each label, and a "Create" row
	// when what was typed matches no label yet. The menu stays open while labels are picked, like the assignee picker.
	let {
		label,
		searchLabel,
		options,
		selected,
		disabled = false,
		class: className = '',
		field = false,
		placeholder = '',
		onchange,
		oncreate
	}: {
		label: string;
		searchLabel: string;
		options: { id: string; label: string; color?: string }[];
		selected: string[];
		disabled?: boolean;
		class?: string;
		// A wide row for a form (the chosen labels, or the placeholder) instead of the small tag button of a card.
		field?: boolean;
		placeholder?: string;
		onchange: (ids: string[]) => void;
		// Makes a new label and resolves with its id (or nothing if it could not be made).
		oncreate?: (name: string) => Promise<string | undefined>;
	} = $props();
	let query = $state('');
	let creating = $state(false);
	const q = $derived(query.trim());
	const shown = $derived(q ? options.filter((o) => o.label.toLowerCase().includes(q.toLowerCase())) : options);
	const canCreate = $derived(!!oncreate && q.length > 0 && !options.some((o) => o.label.toLowerCase() === q.toLowerCase()));
	const chosen = $derived(options.filter((o) => selected.includes(o.id)));
	const toggle = (id: string) => onchange(selected.includes(id) ? selected.filter((x) => x !== id) : [...selected, id]);
	async function create() {
		if (!oncreate || creating || !q) return;
		creating = true;
		try {
			const id = await oncreate(q.slice(0, 50));
			if (id) {
				onchange([...selected, id]);
				query = '';
			}
		} finally {
			creating = false;
		}
	}
</script>

<DropdownMenu.Root onOpenChange={(opened) => { if (!opened) query = ''; }}>
	{#if field}
		<DropdownMenu.Trigger {disabled} aria-label={`${label}: ${chosen.length ? chosen.map((c) => c.label).join(', ') : placeholder || label}`} data-testid="field-labels" class="flex min-h-8 w-full flex-wrap items-center gap-1.5 rounded-md border border-transparent px-2 py-1 text-left text-sm hover:bg-accent focus-visible:border-border disabled:opacity-60 {className}">
			{#each chosen as c (c.id)}
				<span class="inline-flex h-5 items-center gap-1.5 rounded-full border bg-background px-2 text-[11px]"><span class="size-2 rounded-full" style:background={c.color || '#a1a1aa'} aria-hidden="true"></span>{c.label}</span>
			{:else}
				<span class="text-muted-foreground">{placeholder || label}</span>
			{/each}
		</DropdownMenu.Trigger>
	{:else}
		<DropdownMenu.Trigger {disabled} aria-label={label} title={label} data-testid="board-labels" class="flex h-6 min-w-6 items-center justify-center rounded-md border px-1.5 text-muted-foreground hover:bg-accent disabled:opacity-60 {className}">
			<TagIcon class="size-3.5" aria-hidden="true" />
		</DropdownMenu.Trigger>
	{/if}
	<DropdownMenu.Content align="start" class="max-h-80 min-w-56 overflow-y-auto">
		<label class="relative mb-1 block p-1">
			<SearchIcon class="pointer-events-none absolute top-2.5 left-3.5 size-3.5 text-muted-foreground" aria-hidden="true" />
			<!-- Typing here must not start the menu's own letter search or move its focus. -->
			<input
				class="h-7 w-full rounded-md border-0 bg-transparent pr-2 pl-7 text-sm outline-none placeholder:text-muted-foreground"
				placeholder={searchLabel}
				aria-label={searchLabel}
				maxlength="50"
				bind:value={query}
				onkeydown={(e) => {
					e.stopPropagation();
					if (e.key === 'Enter' && canCreate) (e.preventDefault(), create());
				}}
			/>
		</label>
		{#each shown as option (option.id)}
			<DropdownMenu.CheckboxItem checked={selected.includes(option.id)} onCheckedChange={() => toggle(option.id)} closeOnSelect={false}>
				<span class="mr-2 size-2.5 shrink-0 rounded-full" style:background={option.color || '#a1a1aa'} aria-hidden="true"></span>
				<span class="truncate">{option.label}</span>
			</DropdownMenu.CheckboxItem>
		{/each}
		{#if canCreate}
			<DropdownMenu.Item closeOnSelect={false} disabled={creating} onclick={create}>
				<PlusIcon class="size-3.5" aria-hidden="true" />
				<span class="truncate">{m.labels_create_named({ name: q })}</span>
			</DropdownMenu.Item>
		{:else if shown.length === 0}
			<div class="px-2 py-1.5 text-xs text-muted-foreground">{m.labels_none()}</div>
		{/if}
	</DropdownMenu.Content>
</DropdownMenu.Root>
