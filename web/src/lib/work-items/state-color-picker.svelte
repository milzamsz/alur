<script lang="ts">
	import * as Popover from '#lib/components/ui/popover';
	import { defaultStateColor, stateColors } from './state-colors';

	let { value, label, disabled = false, compact = false, onchange }: {
		value: string;
		label: string;
		disabled?: boolean;
		compact?: boolean;
		onchange: (color: string) => void;
	} = $props();

	let open = $state(false);
	const current = $derived(value || defaultStateColor);
</script>

<Popover.Root bind:open>
	<Popover.Trigger
		type="button"
		aria-label={label}
		{disabled}
		class={['shrink-0 rounded-full focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 disabled:opacity-50', compact ? 'relative size-2.5 after:absolute after:-inset-1.5 after:content-[""]' : 'size-6']}
		style="background-color: {current}"
	/>
	<Popover.Content role="dialog" aria-label={label} align="start" class="grid w-max grid-cols-5 gap-2.5 p-3">
		{#each stateColors as { color, label: colorLabel } (color)}
			{@const selected = current.toLowerCase() === color}
			<button
				type="button"
				class={['size-6 rounded-full focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring', selected && 'ring-2 ring-foreground ring-offset-2 ring-offset-popover']}
				style:background-color={color}
				aria-label={colorLabel()}
				aria-pressed={selected}
				onclick={() => {
					open = false;
					onchange(color);
				}}
			></button>
		{/each}
	</Popover.Content>
</Popover.Root>
