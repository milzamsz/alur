<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { client, ApiError, ok } from '#lib/api';
	import MarkdownView from '#lib/markdown-view.svelte';
	import SparklesIcon from '@lucide/svelte/icons/sparkles';
	import RefreshIcon from '@lucide/svelte/icons/refresh-cw';
	import XIcon from '@lucide/svelte/icons/x';

	let { slug, page, onclose }: { slug: string; page: string; onclose: () => void } = $props();
	let text = $state('');
	let busy = $state(true);
	let error = $state('');

	// The summary is written when the card opens and again on demand; it is never stored.
	async function load() {
		busy = true;
		error = '';
		try {
			text = (await ok(client.POST('/api/v2/workspaces/{ws}/pages/{id}/ai/summary', { params: { path: { ws: slug, id: page } } }))).text;
		} catch (e) {
			error = e instanceof ApiError && e.status === 404 ? m.ps_off() : m.ps_error();
		} finally {
			busy = false;
		}
	}
	$effect(() => {
		slug;
		page;
		load();
	});
</script>

<section class="mb-4 max-w-3xl rounded-lg border bg-gradient-to-b from-muted/60 to-transparent p-4" aria-label={m.ps_title()} data-testid="page-summary">
	<div class="mb-2 flex items-center gap-2 text-sm font-medium">
		<SparklesIcon class="size-4" /> {m.ps_title()}
		<span class="ml-auto flex items-center gap-1">
			<button type="button" class="grid size-7 place-items-center rounded-md hover:bg-foreground/5 disabled:opacity-40" aria-label={m.ps_refresh()} title={m.ps_refresh()} disabled={busy} onclick={load}><RefreshIcon class="size-3.5" /></button>
			<button type="button" class="grid size-7 place-items-center rounded-md hover:bg-foreground/5" aria-label={m.ps_close()} title={m.ps_close()} onclick={onclose}><XIcon class="size-3.5" /></button>
		</span>
	</div>
	{#if busy}<p class="text-sm text-muted-foreground" role="status">{m.ps_loading()}</p>
	{:else if error}<p class="text-sm text-muted-foreground" role="alert">{error}</p>
	{:else}<MarkdownView {text} /><p class="mt-2 text-xs text-muted-foreground">{m.ps_powered()}</p>{/if}
</section>
