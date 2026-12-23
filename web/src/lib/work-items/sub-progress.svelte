<script lang="ts">
	import ListChecksIcon from '@lucide/svelte/icons/list-checks';
	import { m } from '#lib/paraglide/messages.js';
	import type { WorkItem } from '#lib/types';

	// Progress of the direct children of a work item: completed over not cancelled and not archived. Nothing is drawn
	// for an item without sub-items. 'chip' is the compact "2/6" of a row or a card; 'bar' adds a bar, for the detail.
	let { item, variant = 'chip', class: klass = '' }: { item: Pick<WorkItem, 'sub_items_total' | 'sub_items_done'>; variant?: 'chip' | 'bar'; class?: string } = $props();

	const total = $derived(item.sub_items_total ?? 0);
	const done = $derived(Math.min(item.sub_items_done ?? 0, total));
	const label = $derived(m.sub_progress({ done, total }));
</script>

{#if total > 0}
	{#if variant === 'bar'}
		<div class="flex items-center gap-2 {klass}" data-testid="sub-progress">
			<span class="text-xs tabular-nums text-muted-foreground">{done}/{total}</span>
			<div class="h-1.5 flex-1 overflow-hidden rounded-full bg-muted" role="progressbar" aria-label={label} aria-valuemin={0} aria-valuemax={total} aria-valuenow={done}>
				<div class="h-full rounded-full bg-primary transition-[width]" style="width:{(done / total) * 100}%"></div>
			</div>
		</div>
	{:else}
		<span class="flex h-6 shrink-0 items-center gap-1 rounded-md border px-1.5 text-xs tabular-nums text-muted-foreground {klass}" role="img" aria-label={label} title={label} data-testid="sub-progress">
			<ListChecksIcon class="size-3.5" aria-hidden="true" />{done}/{total}
		</span>
	{/if}
{/if}
