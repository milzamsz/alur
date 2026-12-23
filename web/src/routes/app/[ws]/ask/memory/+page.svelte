<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { session } from '#lib/session.svelte';
	import { ai, loadAi } from '#lib/ai.svelte';
	import MemoryPanel from '#lib/ai/memory-panel.svelte';

	const slug = $derived(page.params.ws ?? '');
	const staff = $derived(['owner', 'admin'].includes(session.workspaces.find((w) => w.slug === slug)?.role ?? ''));
	$effect(() => loadAi(slug));
</script>

<svelte:head><title>{m.aiw_memory()}</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-2xl space-y-4 p-6">
		<div>
			<h1 class="text-lg font-semibold">{m.aiw_memory()}</h1>
			<p class="mt-1 text-sm text-muted-foreground">{m.aiw_memory_hint()}</p>
		</div>
		{#if !staff}
			<p class="text-sm text-muted-foreground">{m.aiw_only_admins()}</p>
		{:else if ai.enabled && !ai.memory}
			<p class="rounded-lg border p-4 text-sm text-muted-foreground">{m.ais_turned_off()}</p>
		{:else if ai.enabled}
			<MemoryPanel {slug} />
		{:else if ai.ready}
			<p class="rounded-lg border p-4 text-sm text-muted-foreground">{m.aiw_off()} {m.aiw_off_admin()}</p>
		{/if}
	</div>
</div>
