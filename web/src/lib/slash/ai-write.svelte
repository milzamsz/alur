<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { client, ApiError, ok } from '#lib/api';

	// Asks the assistant for text to put in a page. It only returns the text; the caller decides where it goes.
	let { slug, page, x, y, onwrite, oncancel }: { slug: string; page: string; x: number; y: number; onwrite: (text: string) => void; oncancel: () => void } = $props();
	let prompt = $state('');
	let busy = $state(false);
	let error = $state('');
	let box: HTMLInputElement | undefined = $state();
	$effect(() => box?.focus());

	async function go(e: Event) {
		e.preventDefault();
		if (prompt.trim().length < 3 || busy) return;
		busy = true;
		error = '';
		try {
			const r = await ok(client.POST('/api/v2/workspaces/{ws}/ai/write', { params: { path: { ws: slug } }, body: { prompt, page_id: page } }));
			onwrite(r.text);
		} catch (err) {
			error = err instanceof ApiError && err.status === 404 ? m.aw_off() : m.aw_error();
			busy = false;
		}
	}
</script>

<svelte:window onkeydown={(e) => e.key === 'Escape' && oncancel()} />

<form class="fixed z-50 w-80 rounded-lg border bg-popover p-3 text-sm shadow-lg" style="left: {x}px; top: {y}px" onsubmit={go} data-testid="ai-write" aria-label={m.sl_write_ai()}>
	<label class="mb-1 block text-xs font-medium text-muted-foreground" for="ai-write-prompt">{m.aw_prompt()}</label>
	<input id="ai-write-prompt" class="h-9 w-full rounded-md border bg-background px-3" bind:this={box} bind:value={prompt} maxlength="500" placeholder={m.aw_placeholder()} />
	{#if error}<p role="alert" class="mt-2 text-xs text-destructive">{error}</p>{/if}
	<div class="mt-2 flex justify-end gap-2">
		<button type="button" class="h-8 rounded-md px-3 hover:bg-foreground/5" onclick={oncancel}>{m.aw_cancel()}</button>
		<button class="h-8 rounded-md bg-primary px-3 text-primary-foreground disabled:opacity-60" disabled={busy || prompt.trim().length < 3}>{busy ? m.aw_writing() : m.aw_write()}</button>
	</div>
</form>
