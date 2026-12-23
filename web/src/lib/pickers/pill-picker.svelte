<script lang="ts">
	import type { Component } from 'svelte';
	import type { LucideProps } from '@lucide/svelte';
	import CheckIcon from '@lucide/svelte/icons/check';
	import SearchIcon from '@lucide/svelte/icons/search';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu';
	import ChevronDownIcon from '@lucide/svelte/icons/chevron-down';
	import PriorityIcon from '#lib/priority-icon.svelte';

	type Option = { value: string; label: string; color?: string; icon?: Component<LucideProps>; iconClass?: string; priority?: string };
	// One picker for a short list of choices (a state, a priority, a cycle): a pill that shows the choice and opens a menu.
	// The same look and the same keys everywhere it is used; the value it holds is on the button as data-value.
	// With `searchable`, the menu starts with a search field, as Plane's state picker does.
	let {
		label,
		options,
		value = $bindable(''),
		disabled = false,
		class: className = '',
		searchable = false,
		searchLabel = '',
		onchange
	}: { label: string; options: Option[]; value: string; disabled?: boolean; class?: string; searchable?: boolean; searchLabel?: string; onchange?: (value: string) => void } = $props();
	const current = $derived(options.find((o) => o.value === value));
	let query = $state('');
	const shown = $derived(query.trim() ? options.filter((o) => o.label.toLowerCase().includes(query.trim().toLowerCase())) : options);
</script>

<DropdownMenu.Root onOpenChange={(opened) => { if (!opened) query = ''; }}>
	<DropdownMenu.Trigger {disabled} aria-label={current ? `${label}: ${current.label}` : label} data-value={value} class="flex h-8 w-full items-center gap-2 rounded-md border border-transparent px-2 text-left text-sm hover:bg-accent focus-visible:border-border disabled:opacity-60 {className}">
		{#if current?.priority}<PriorityIcon priority={current.priority} />{/if}
		{#if current?.icon}{@const Icon = current.icon}<Icon class="size-3.5 shrink-0 {current.iconClass ?? ''}" aria-hidden="true" />{/if}
		{#if current?.color}<span class="size-2.5 shrink-0 rounded-full" style="background:{current.color}" aria-hidden="true"></span>{/if}
		<span class="min-w-0 flex-1 truncate">{current?.label ?? ''}</span>
		<ChevronDownIcon class="size-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
	</DropdownMenu.Trigger>
	<DropdownMenu.Content align="start" class="max-h-80 min-w-44 overflow-y-auto">
		{#if searchable}
			<label class="relative mb-1 block p-1">
				<SearchIcon class="pointer-events-none absolute top-2.5 left-3.5 size-3.5 text-muted-foreground" aria-hidden="true" />
				<!-- Typing here must not start the menu's own letter search or move its focus. -->
				<input class="h-7 w-full rounded-md border-0 bg-transparent pr-2 pl-7 text-sm outline-none placeholder:text-muted-foreground" placeholder={searchLabel} aria-label={searchLabel} bind:value={query} onkeydown={(e) => e.stopPropagation()} />
			</label>
		{/if}
		{#each shown as o (o.value)}
			<DropdownMenu.Item onclick={() => (onchange ? onchange(o.value) : (value = o.value))} data-active={o.value === value}>
				{#if o.priority}<PriorityIcon priority={o.priority} />{/if}
				{#if o.icon}{@const Icon = o.icon}<Icon class="size-3.5 shrink-0 {o.iconClass ?? ''}" aria-hidden="true" />{/if}
				{#if o.color}<span class="size-2.5 rounded-full" style="background:{o.color}" aria-hidden="true"></span>{/if}
				<span class="flex-1">{o.label}</span>
				{#if o.value === value}<span class="text-xs text-muted-foreground" aria-hidden="true"><CheckIcon class="size-3.5" aria-hidden="true" /></span>{/if}
			</DropdownMenu.Item>
		{/each}
	</DropdownMenu.Content>
</DropdownMenu.Root>
