<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { onMount } from 'svelte';

	// Asks for the address of a link where the selection is. An empty answer takes the link away.
	let { x, y, url = '', onsubmit, oncancel }: { x: number; y: number; url?: string; onsubmit: (url: string) => void; oncancel: () => void } = $props();
	let value = $state('');
	let bad = $state(false);
	let input = $state<HTMLInputElement>();
	onMount(() => {
		value = url;
		input?.focus();
		input?.select();
	});
	function submit(e: Event) {
		e.preventDefault();
		const v = value.trim();
		if (v && !/^(https?:\/\/|\/|mailto:)/i.test(v)) return void (bad = true);
		onsubmit(v);
	}
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<form class="fixed z-50 w-80 rounded-lg border bg-popover p-3 shadow-lg" style="left:{x}px;top:{y}px" onsubmit={submit} onkeydown={(e) => e.key === 'Escape' && (e.preventDefault(), oncancel())} data-testid="link-box">
	<label class="mb-1 block text-xs text-muted-foreground" for="link-box-url">{m.sl_link_url()}</label>
	<input id="link-box-url" bind:this={input} bind:value type="text" inputmode="url" placeholder={m.sl_link_url_placeholder()} class="h-8 w-full rounded-md border bg-background px-2 text-sm" aria-invalid={bad} oninput={() => (bad = false)} />
	{#if bad}<p class="mt-1 text-xs text-destructive" role="alert">{m.sl_link_bad()}</p>{/if}
</form>
