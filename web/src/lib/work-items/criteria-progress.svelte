<script lang="ts">
	import CircleCheckIcon from '@lucide/svelte/icons/circle-check';
	import { m } from '#lib/paraglide/messages.js';
	import type { WorkItem } from '#lib/types';

	// The acceptance criteria of a work item as a small "2/5" chip for a row or a card. Nothing is drawn without criteria.
	let { item, class: klass = '' }: { item: Pick<WorkItem, 'criteria_total' | 'criteria_done'>; class?: string } = $props();

	const total = $derived(item.criteria_total ?? 0);
	const done = $derived(Math.min(item.criteria_done ?? 0, total));
	const label = $derived(m.crit_count({ done, total }));
</script>

{#if total > 0}
	<span class="flex h-6 shrink-0 items-center gap-1 rounded-md border px-1.5 text-xs tabular-nums text-muted-foreground {klass}" role="img" aria-label={label} title={label} data-testid="criteria-progress">
		<CircleCheckIcon class="size-3.5" aria-hidden="true" />{done}/{total}
	</span>
{/if}
