<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import Chat from '#lib/ai/chat.svelte';

	const slug = $derived(page.params.ws ?? '');
	const id = $derived(page.params.id ?? '');
</script>

<svelte:head><title>{m.ai_title()}</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-2xl p-6">
		{#key id}<Chat {slug} thread={id} />{/key}
		<p class="mt-4 text-center text-xs text-muted-foreground">{m.aiw_disclaimer()}</p>
	</div>
</div>
