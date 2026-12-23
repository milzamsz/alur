<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { client, ok } from '#lib/api';
	import { session } from '#lib/session.svelte';
	import { ai, loadAi } from '#lib/ai.svelte';
	import type { components } from '#lib/api/schema';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import BotIcon from '@lucide/svelte/icons/bot';

	const slug = $derived(page.params.ws ?? '');
	const staff = $derived(['owner', 'admin'].includes(session.workspaces.find((w) => w.slug === slug)?.role ?? ''));
	let agents = $state<components['schemas']['AiAgent'][]>([]);
	let loaded = $state(false);
	$effect(() => loadAi(slug));
	$effect(() => {
		if (!ai.enabled) return;
		ok(client.GET('/api/v2/workspaces/{ws}/ai/agents', { params: { path: { ws: slug } } }))
			.then((r) => (agents = r.items))
			.catch(() => (agents = []))
			.finally(() => (loaded = true));
	});
</script>

<svelte:head><title>{m.ag_title()}</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-2xl space-y-5 p-6">
		<div>
			<h1 class="text-lg font-semibold">{m.ag_title()}</h1>
			<p class="mt-1 text-sm text-muted-foreground">{m.ag_hint()}</p>
		</div>
		{#if ai.enabled}
			<div class="flex items-center gap-2">
				<h2 class="text-sm font-medium">{m.ag_workspace()}</h2><span class="rounded bg-muted px-1.5 text-xs" data-testid="agent-count">{agents.length}</span>
				{#if staff}<a class="ml-auto flex h-9 items-center gap-1.5 rounded-md bg-primary px-3 text-sm font-medium text-primary-foreground" href="/app/{slug}/ask/agents/new"><PlusIcon class="size-4" /> {m.ag_create()}</a>{/if}
			</div>
			<div data-testid="agents">
				{#if loaded && agents.length === 0}
					<div class="rounded-lg border p-10 text-center"><BotIcon class="mx-auto mb-3 size-8 text-muted-foreground" /><p class="text-sm font-medium">{m.ag_none()}</p><p class="mt-1 text-sm text-muted-foreground">{m.ag_none_hint()}</p></div>
				{:else}
					<ul class="space-y-2">
						{#each agents as g (g.id)}
							<li>
								<a class="flex items-start gap-3 rounded-lg border px-4 py-3 hover:bg-foreground/[.03] {staff ? '' : 'pointer-events-none'}" href="/app/{slug}/ask/agents/{g.id}">
									<BotIcon class="mt-0.5 size-5 text-muted-foreground" />
									<span class="min-w-0 flex-1"><span class="block text-sm font-medium">{g.name}</span>{#if g.description}<span class="block text-xs text-muted-foreground">{g.description}</span>{/if}</span>
									{#if staff && g.triggers.length}<span class="rounded border px-2 py-0.5 text-xs">{m.ag_triggers_count({ count: g.triggers.length })}</span>{/if}
								</a>
							</li>
						{/each}
					</ul>
				{/if}
			</div>
		{:else if ai.ready}
			<p class="rounded-lg border p-4 text-sm text-muted-foreground">{m.aiw_off()} {m.aiw_off_admin()}</p>
		{/if}
	</div>
</div>
