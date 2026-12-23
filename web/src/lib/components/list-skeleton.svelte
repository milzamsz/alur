<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { Skeleton } from '#lib/components/ui/skeleton';

	// Rows that stand where a list will be, so the page does not jump when its items arrive. Announced as loading.
	let { rows = 4 }: { rows?: number } = $props();
</script>

<div class="space-y-3 py-1" role="status" aria-label={m.common_loading()} data-testid="list-skeleton">
	{#each Array.from({ length: rows }, (_, i) => i) as n (n)}
		<div class="flex items-center gap-3"><Skeleton class="size-8 shrink-0 rounded-md" /><div class="flex-1 space-y-1.5"><Skeleton class={n % 2 ? 'h-3.5 w-2/5' : 'h-3.5 w-3/5'} /><Skeleton class="h-3 w-4/5 max-w-md" /></div></div>
	{/each}
</div>
