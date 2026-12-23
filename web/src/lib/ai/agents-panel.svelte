<script lang="ts">
	import XIcon from '@lucide/svelte/icons/x';
	import { m } from '#lib/paraglide/messages.js';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { toast } from 'svelte-sonner';
	import type { components } from '#lib/api/schema';

	let { slug }: { slug: string } = $props();
	let agents = $state<components['schemas']['AiAgent'][]>([]);
	let name = $state('');
	let instructions = $state('');
	let error = $state('');
	async function load() {
		try {
			agents = (await ok(client.GET('/api/v2/workspaces/{ws}/ai/agents', { params: { path: { ws: slug } } }))).items;
		} catch {
			agents = [];
		}
	}
	$effect(() => {
		slug;
		load();
	});
	async function addAgent(e: Event) {
		e.preventDefault();
		error = '';
		try {
			await ok(client.POST('/api/v2/workspaces/{ws}/ai/agents', { params: { path: { ws: slug } }, body: { name, instructions } }));
			name = instructions = '';
			await load();
		} catch (err) {
			error = errorText(err, m.as_error());
		}
	}
	async function removeAgent(id: string) {
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/ai/agents/{id}', { params: { path: { ws: slug, id } } }));
			await load();
		} catch (err) {
			toast.error(errorText(err, m.as_error()));
		}
	}
</script>

<section class="space-y-3 text-sm" data-testid="agents">
		<h2 class="font-medium">{m.as_agents()}</h2>
		<form class="space-y-2" onsubmit={addAgent} aria-label={m.as_add_agent()}>
			<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.as_agent_name()}</span><input class="h-9 rounded-md border bg-background px-3" bind:value={name} maxlength="60" /></label>
			<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.as_agent_instructions()}</span><textarea class="min-h-20 rounded-md border bg-background p-2" bind:value={instructions} maxlength="2000"></textarea></label>
			<button class="h-9 rounded-md border px-3 hover:bg-foreground/[.04]">{m.as_add_agent()}</button>
		</form>
		{#if agents.length === 0}<p class="text-muted-foreground">{m.as_no_agents()}</p>{:else}
			<ul class="divide-y rounded-lg border">{#each agents as g (g.id)}<li class="flex items-start gap-3 px-3 py-2"><span class="min-w-0 flex-1"><span class="block font-medium">{g.name}</span><span class="block text-xs text-muted-foreground">{g.instructions}</span></span><button class="text-xs text-destructive hover:underline" aria-label={m.as_remove_agent({ name: g.name })} onclick={() => removeAgent(g.id)}><XIcon class="size-3.5" aria-hidden="true" /></button></li>{/each}</ul>
		{/if}
	</section>
{#if error}<p role="alert" class="text-sm text-destructive">{error}</p>{/if}
