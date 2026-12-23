<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import Chat from '#lib/ai/chat.svelte';

	const slug = $derived(page.params.ws ?? '');
	const start = $derived(page.url.searchParams.get('q') ?? '');
	const suggestions = $derived([m.aiw_s1(), m.aiw_s2()]);
</script>

<svelte:head><title>{m.ai_title()}</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="mx-auto flex min-h-full max-w-2xl flex-col justify-center gap-5 p-6">
		<h1 class="text-center text-2xl font-semibold">{m.aiw_home()}</h1>
		{#key start}<Chat {slug} initial={start} {suggestions} onthread={(id) => goto(`/app/${slug}/ask/t/${id}`, { replaceState: true })} />{/key}
		<p class="text-center text-xs text-muted-foreground">{m.aiw_disclaimer()}</p>
	</div>
</div>
