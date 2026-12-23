<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import XIcon from '@lucide/svelte/icons/x';

	// Chips for what is chosen and a select to add one more. Plain controls, so the keyboard and a screen reader work.
	let { options, selected = $bindable([]), label, placeholder, removeLabel, disabled = false, onchange, emptyMessage }: {
		options: { id: string; label: string; color?: string }[];
		selected: string[];
		label: string;
		placeholder: string;
		removeLabel: (name: string) => string;
		disabled?: boolean;
		onchange?: (ids: string[]) => void;
		emptyMessage?: string;
	} = $props();
	function select(next: string[]) {
		if (onchange) onchange(next);
		else selected = next;
	}
	const name = (id: string) => options.find((o) => o.id === id)?.label ?? id;
	const rest = $derived(options.filter((o) => !selected.includes(o.id)));
</script>

<div class="flex flex-wrap items-center gap-1.5">
	{#each selected as id (id)}
		{@const color = options.find((option) => option.id === id)?.color}
		<span class="inline-flex items-center gap-1 rounded-full border bg-muted/50 py-0.5 pl-2 pr-1 text-xs">
			{#if color}<span class="size-2 rounded-full" style:background={color} aria-hidden="true"></span>{/if}
			{name(id)}
			<button type="button" class="grid size-4 place-items-center rounded-full hover:bg-accent" {disabled} aria-label={removeLabel(name(id))} onclick={() => select(selected.filter((x) => x !== id))}><XIcon class="size-3" /></button>
		</span>
	{/each}
	{#if options.length === 0}
		<span class="text-xs text-muted-foreground">{emptyMessage ?? m.cw_none_yet()}</span>
	{:else if rest.length}
		<select class="h-8 max-w-44 rounded-md border bg-background px-2 text-xs text-muted-foreground" {disabled} aria-label={label} value="" onchange={(e) => { const v = e.currentTarget.value; if (v) select([...selected, v]); e.currentTarget.value = ''; }}>
			<option value="">{placeholder}</option>
			{#each rest as o (o.id)}<option value={o.id}>{o.label}</option>{/each}
		</select>
	{/if}
</div>
