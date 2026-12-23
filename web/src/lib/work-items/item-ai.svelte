<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { ai, loadAi } from '#lib/ai.svelte';

	let { slug, ref, seq }: { slug: string; ref: string; seq: number } = $props();
	let text = $state('');
	let error = $state('');
	let busy = $state(false);
	$effect(() => loadAi(slug));
	$effect(() => {
		void seq;
		text = error = '';
	});
	async function run() {
		busy = true;
		error = '';
		try {
			text = (await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/ai/summary', { params: { path: { ws: slug, ref, seq } } }))).text;
		} catch (e) {
			error = errorText(e, m.ai_error());
		} finally {
			busy = false;
		}
	}
</script>

{#if ai.enabled}
	<section class="space-y-2 border-t px-4 py-3 text-sm" data-testid="item-ai">
		<div class="flex items-center gap-2">
			<button class="rounded-md border px-2.5 py-1 hover:bg-foreground/[.04] disabled:opacity-60" disabled={busy} onclick={run}>{busy ? m.ai_asking() : m.ai_summarize()}</button>
		</div>
		{#if error}<p role="alert" class="text-destructive">{error}</p>{/if}
		{#if text}
			<div class="rounded-md bg-muted/40 p-3"><h3 class="mb-1 text-xs font-medium text-muted-foreground">{m.ai_summary()}</h3><p class="whitespace-pre-wrap">{text}</p><p class="mt-2 text-xs text-muted-foreground">{m.ai_notice()}</p></div>
		{/if}
	</section>
{/if}
