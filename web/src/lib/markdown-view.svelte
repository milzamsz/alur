<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { render } from '#lib/markdown';
	import { markMentions } from '#lib/mentions';

	// The text as it reads: headings, lists, tables. render() escapes everything, so the HTML holds only its own tags.
	let { text, class: klass = '', mentions = false }: { text: string; class?: string; mentions?: boolean } = $props();
	const html = $derived(mentions ? markMentions(render(text)) : render(text));
</script>

<div class="markdown text-sm {klass}" data-testid="markdown-preview">
	{#if text.trim()}{@html html}{:else}<p class="text-muted-foreground">{m.tb_empty_preview()}</p>{/if}
</div>
