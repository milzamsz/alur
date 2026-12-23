<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';

	// Quick choices beside a date box: today, tomorrow, next week, and clear. The date box itself stays for any other day.
	let { id, value = '', onpick, disabled = false, class: className = '' }: { id: string; value?: string; onpick: (iso: string) => void; disabled?: boolean; class?: string } = $props();

	const iso = (offset: number) => {
		const d = new Date();
		d.setDate(d.getDate() + offset);
		return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
	};
	const chip = 'h-6 rounded-full border px-2 text-[11px] text-muted-foreground hover:bg-accent hover:text-foreground disabled:opacity-50';
</script>

<div class="space-y-1">
<input {id} type="date" {value} {disabled} class={className} onchange={(event) => onpick(event.currentTarget.value)} />
<span class="flex flex-wrap gap-1" role="group" aria-label={m.dq_group()}>
	<button type="button" class={chip} {disabled} onclick={() => onpick(iso(0))}>{m.dq_today()}</button>
	<button type="button" class={chip} {disabled} onclick={() => onpick(iso(1))}>{m.dq_tomorrow()}</button>
	<button type="button" class={chip} {disabled} onclick={() => onpick(iso(7))}>{m.dq_next_week()}</button>
	{#if value}<button type="button" class={chip} {disabled} onclick={() => onpick('')}>{m.dq_clear()}</button>{/if}
</span>
</div>
