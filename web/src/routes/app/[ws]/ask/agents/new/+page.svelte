<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { session } from '#lib/session.svelte';
	import AgentForm from '#lib/ai/agent-form.svelte';
	import PencilIcon from '@lucide/svelte/icons/pencil';
	import BotIcon from '@lucide/svelte/icons/bot';
	import ArrowIcon from '@lucide/svelte/icons/arrow-right';

	const slug = $derived(page.params.ws ?? '');
	const staff = $derived(['owner', 'admin'].includes(session.workspaces.find((w) => w.slug === slug)?.role ?? ''));
	// Templates are a start: the person reads and changes them before saving.
	const templates = $derived([
		{ id: 'triage', name: m.ag_tpl_triage(), description: m.ag_tpl_triage_d(), instructions: m.ag_tpl_triage_i(), triggers: [{ kind: 'item_created' as const }] },
		{ id: 'standup', name: m.ag_tpl_standup(), description: m.ag_tpl_standup_d(), instructions: m.ag_tpl_standup_i(), triggers: [{ kind: 'schedule' as const, every: 'daily' as const }] },
		{ id: 'spec', name: m.ag_tpl_spec(), description: m.ag_tpl_spec_d(), instructions: m.ag_tpl_spec_i(), triggers: [{ kind: 'mention' as const }] }
	]);
	let chosen = $state<(typeof templates)[number] | { id: 'scratch'; name: ''; description: ''; instructions: ''; triggers: [] } | null>(null);
</script>

<svelte:head><title>{m.ag_new_title()}</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-2xl space-y-5 p-6">
		<h1 class="text-lg font-semibold">{m.ag_new_title()}</h1>
		{#if !staff}
			<p class="text-sm text-muted-foreground">{m.ag_admins_only()}</p>
		{:else if chosen}
			{#key chosen.id}<AgentForm {slug} start={chosen} />{/key}
		{:else}
			<button class="flex w-full items-center gap-3 rounded-lg border px-4 py-3 text-left hover:bg-foreground/[.03]" onclick={() => (chosen = { id: 'scratch', name: '', description: '', instructions: '', triggers: [] })} data-testid="agent-scratch">
				<span class="grid size-9 place-items-center rounded-md bg-muted"><PencilIcon class="size-4" /></span>
				<span class="min-w-0 flex-1"><span class="block text-sm font-medium">{m.ag_scratch()}</span><span class="block text-xs text-muted-foreground">{m.ag_scratch_hint()}</span></span>
				<ArrowIcon class="size-4 text-muted-foreground" />
			</button>
			<h2 class="pt-2 text-sm text-muted-foreground">{m.ag_templates()}</h2>
			<ul class="grid gap-3 sm:grid-cols-3" data-testid="agent-templates">
				{#each templates as t (t.id)}
					<li><button class="flex h-full w-full flex-col gap-2 rounded-lg border p-4 text-left hover:bg-foreground/[.03]" onclick={() => (chosen = t)}>
						<span class="grid size-9 place-items-center rounded-md bg-muted"><BotIcon class="size-4" /></span>
						<span class="text-sm font-medium">{t.name}</span><span class="text-xs text-muted-foreground">{t.description}</span>
					</button></li>
				{/each}
			</ul>
		{/if}
	</div>
</div>
