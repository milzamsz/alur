<script lang="ts">
	import BanIcon from '@lucide/svelte/icons/ban';
	import { m } from '#lib/paraglide/messages.js';
	import type { WorkItem } from '#lib/types';

	// A small icon on a card or row while an open item blocks this work item. Nothing is drawn otherwise.
	let { item, class: klass = '' }: { item: Pick<WorkItem, 'blocked'>; class?: string } = $props();
	const label = m.wi_blocked();
</script>

{#if item.blocked}
	<span class="flex h-6 shrink-0 items-center rounded-md border border-red-300 px-1.5 text-red-700 dark:text-red-400 {klass}" role="img" aria-label={label} title={label} data-testid="blocked-flag">
		<BanIcon class="size-3.5" aria-hidden="true" />
	</span>
{/if}
