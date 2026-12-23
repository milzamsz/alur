<script lang="ts">
	import type { Snippet } from 'svelte';
	import type { ClassValue } from 'svelte/elements';
	import UploadIcon from '@lucide/svelte/icons/upload';
	import { m } from '#lib/paraglide/messages.js';

	// Shows "Drop files to attach" while files are dragged over it. With `ondrop` it takes the files itself (a Files list);
	// without it the editor inside handles the drop, because it knows where in the text the files go.
	let { ondrop, disabled = false, class: className = '', children }: { ondrop?: (files: File[]) => void; disabled?: boolean; class?: ClassValue; children: Snippet } = $props();
	let depth = $state(0);
	const hasFiles = (e: DragEvent) => !disabled && !!e.dataTransfer?.types.includes('Files');
</script>

<div
	role="presentation"
	class={['relative', className]}
	ondragenter={(e) => hasFiles(e) && depth++}
	ondragover={(e) => { if (ondrop && hasFiles(e)) e.preventDefault(); }}
	ondragleave={(e) => hasFiles(e) && (depth = Math.max(0, depth - 1))}
	ondrop={(e) => {
		depth = 0;
		if (!ondrop || e.defaultPrevented || !e.dataTransfer?.files.length || disabled) return;
		e.preventDefault();
		ondrop(Array.from(e.dataTransfer.files));
	}}
>
	{@render children()}
	{#if depth > 0}
		<div class="pointer-events-none absolute inset-0 z-20 grid place-items-center rounded-md border-2 border-dashed border-ring bg-background/80 text-sm font-medium" aria-hidden="true" data-testid="drop-overlay">
			<span class="flex items-center gap-2"><UploadIcon class="size-4" />{m.files_drop()}</span>
		</div>
	{/if}
</div>
