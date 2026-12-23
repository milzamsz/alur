<script lang="ts">
	// Priority as Plane draws it: urgent is a red square with an exclamation mark, high, medium and low are three
	// bars with as many filled as the priority is high, and none is a dash.
	let { priority, class: className = 'size-4' }: { priority: string; class?: string } = $props();
	const bars = $derived(priority === 'high' ? 3 : priority === 'medium' ? 2 : priority === 'low' ? 1 : 0);
	const tone = $derived(priority === 'high' ? 'text-orange-600 dark:text-orange-400' : priority === 'medium' ? 'text-amber-500 dark:text-amber-400' : 'text-sky-500 dark:text-sky-400');
</script>

{#if priority === 'urgent'}
	<svg viewBox="0 0 16 16" class="shrink-0 {className}" aria-hidden="true" data-priority="urgent">
		<rect x="1.5" y="1.5" width="13" height="13" rx="3" class="fill-red-600" />
		<rect x="7.2" y="4" width="1.6" height="5.2" rx=".8" fill="#fff" />
		<circle cx="8" cy="11.4" r=".95" fill="#fff" />
	</svg>
{:else if bars > 0}
	<svg viewBox="0 0 16 16" class="shrink-0 {className}" aria-hidden="true" data-priority={priority}>
		{#each [0, 1, 2] as i (i)}
			<rect x={2 + i * 4.5} y={13.5 - (4 + i * 3.5)} width="3" height={4 + i * 3.5} rx="1" class={i < bars ? `fill-current ${tone}` : 'fill-muted-foreground/30'} />
		{/each}
	</svg>
{:else}
	<svg viewBox="0 0 16 16" class="shrink-0 text-muted-foreground {className}" aria-hidden="true" data-priority="none">
		<rect x="3.5" y="7.2" width="9" height="1.6" rx=".8" class="fill-current" />
	</svg>
{/if}
