<script lang="ts">
	import SearchIcon from '@lucide/svelte/icons/search';
	import UserIcon from '@lucide/svelte/icons/user';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu';
	import { initials } from '#lib/people';

	// The assignees of an item as a pill: avatars of who is chosen, and a menu with a search field and a check for each person.
	// The menu stays open while people are picked, as in Plane.
	let {
		label,
		placeholder,
		searchLabel,
		options,
		selected,
		disabled = false,
		class: className = '',
		onchange
	}: { label: string; placeholder: string; searchLabel: string; options: { id: string; label: string }[]; selected: string[]; disabled?: boolean; class?: string; onchange: (ids: string[]) => void } = $props();
	let query = $state('');
	const shown = $derived(query.trim() ? options.filter((o) => o.label.toLowerCase().includes(query.trim().toLowerCase())) : options);
	const chosen = $derived(options.filter((o) => selected.includes(o.id)));
	const toggle = (id: string) => onchange(selected.includes(id) ? selected.filter((x) => x !== id) : [...selected, id]);
</script>

<DropdownMenu.Root onOpenChange={(opened) => { if (!opened) query = ''; }}>
	<DropdownMenu.Trigger {disabled} aria-label={`${label}: ${chosen.length ? chosen.map((p) => p.label).join(', ') : placeholder}`} data-testid="board-assignees" class="flex h-8 min-w-8 items-center gap-1.5 rounded-md border border-transparent px-1.5 text-sm text-muted-foreground hover:bg-accent focus-visible:border-border disabled:opacity-60 {className}">
		{#if chosen.length}
			<span class="flex -space-x-1.5" aria-hidden="true">
				{#each chosen.slice(0, 3) as person (person.id)}
					<span class="grid size-5 place-items-center rounded-full bg-muted text-foreground ring-2 ring-card"><UserIcon class="size-3" /></span>
				{/each}
			</span>
			<span class="max-w-28 truncate text-foreground">{chosen.map((p) => p.label).join(', ')}</span>
		{:else}
			<UserIcon class="size-3.5 shrink-0" aria-hidden="true" />
			<span class="truncate">{placeholder}</span>
		{/if}
	</DropdownMenu.Trigger>
	<DropdownMenu.Content align="start" class="max-h-80 min-w-56 overflow-y-auto">
		<label class="relative mb-1 block p-1">
			<SearchIcon class="pointer-events-none absolute top-2.5 left-3.5 size-3.5 text-muted-foreground" aria-hidden="true" />
			<!-- Typing here must not start the menu's own letter search or move its focus. -->
			<input class="h-7 w-full rounded-md border-0 bg-transparent pr-2 pl-7 text-sm outline-none placeholder:text-muted-foreground" placeholder={searchLabel} aria-label={searchLabel} bind:value={query} onkeydown={(e) => e.stopPropagation()} />
		</label>
		{#each shown as person (person.id)}
			<DropdownMenu.CheckboxItem checked={selected.includes(person.id)} onCheckedChange={() => toggle(person.id)} closeOnSelect={false}>
				<span class="mr-2 grid size-5 place-items-center rounded-full bg-muted text-[9px] font-medium" aria-hidden="true">{initials(person.label)}</span>
				<span class="truncate">{person.label}</span>
			</DropdownMenu.CheckboxItem>
		{/each}
	</DropdownMenu.Content>
</DropdownMenu.Root>
