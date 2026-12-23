<script lang="ts">
	import { markClass } from '#lib/workspace-logo';

	// The small square a workspace wears: its emoji, or the first letter of its name, on its color.
	let { name, emoji = '', color = '', size = 'size-6' }: { name: string; emoji?: string; color?: string; size?: string } = $props();
</script>

<span class="grid {size} shrink-0 place-items-center rounded text-xs font-semibold {markClass(color)}" aria-hidden="true">{emoji || (name.trim()[0] ?? '?').toUpperCase()}</span>
