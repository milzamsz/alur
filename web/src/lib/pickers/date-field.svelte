<script lang="ts">
	import { formatDate } from '#lib/priority';
	import { m } from '#lib/paraglide/messages.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu';
	import CalendarSearchIcon from '@lucide/svelte/icons/calendar-search';

	// A date as a form row, as Plane draws it: a quiet button with the date or a prompt. It opens a short menu (today,
	// tomorrow, next week, another day, clear); "another day" opens the browser's own date picker.
	let { id, value = '', placeholder, label, onpick, disabled = false }: { id: string; value?: string; placeholder: string; label: string; onpick: (iso: string) => void; disabled?: boolean } = $props();
	let box = $state<HTMLInputElement | null>(null);
	const iso = (offset: number) => {
		const d = new Date();
		d.setDate(d.getDate() + offset);
		return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
	};
	function another() {
		// the menu is closing and takes focus back as it does; the date picker opens after that
		setTimeout(() => {
			try {
				box?.showPicker();
			} catch {
				box?.focus();
			}
		}, 0);
	}
</script>

<span class="relative block">
	<DropdownMenu.Root>
		<DropdownMenu.Trigger {id} {disabled} aria-label={`${label}: ${value ? formatDate(value) : placeholder}`} data-value={value} class="flex h-8 w-full items-center rounded-md border border-transparent px-2 text-left text-sm hover:bg-accent focus-visible:border-border disabled:opacity-60 {value ? '' : 'text-muted-foreground'}">{value ? formatDate(value) : placeholder}</DropdownMenu.Trigger>
		<DropdownMenu.Content align="start" class="min-w-44">
			<DropdownMenu.Item onclick={() => onpick(iso(0))}>{m.dq_today()}</DropdownMenu.Item>
			<DropdownMenu.Item onclick={() => onpick(iso(1))}>{m.dq_tomorrow()}</DropdownMenu.Item>
			<DropdownMenu.Item onclick={() => onpick(iso(7))}>{m.dq_next_week()}</DropdownMenu.Item>
			<DropdownMenu.Item onclick={another}><CalendarSearchIcon class="size-4" aria-hidden="true" /> {m.dq_pick()}</DropdownMenu.Item>
			{#if value}<DropdownMenu.Separator /><DropdownMenu.Item onclick={() => onpick('')}>{m.dq_clear()}</DropdownMenu.Item>{/if}
		</DropdownMenu.Content>
	</DropdownMenu.Root>
	<!-- the date itself: set by the menu, or chosen in the browser's date picker, which opens beside this box, so it covers the button -->
	<input bind:this={box} id="{id}-input" type="date" {value} {disabled} tabindex="-1" aria-hidden="true" class="pointer-events-none absolute inset-0 size-full opacity-0" onchange={(e) => onpick(e.currentTarget.value)} />
</span>
