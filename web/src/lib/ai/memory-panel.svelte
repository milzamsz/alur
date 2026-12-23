<script lang="ts">
	import XIcon from '@lucide/svelte/icons/x';
	import { m } from '#lib/paraglide/messages.js';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { toast } from 'svelte-sonner';
	import type { components } from '#lib/api/schema';

	let { slug }: { slug: string } = $props();
	let memories = $state<components['schemas']['AiMemory'][]>([]);
	let fact = $state('');
	let error = $state('');
	async function load() {
		try {
			memories = (await ok(client.GET('/api/v2/workspaces/{ws}/ai/memories', { params: { path: { ws: slug } } }))).items;
		} catch {
			memories = [];
		}
	}
	$effect(() => {
		slug;
		load();
	});
	async function remember(e: Event) {
		e.preventDefault();
		error = '';
		try {
			await ok(client.POST('/api/v2/workspaces/{ws}/ai/memories', { params: { path: { ws: slug } }, body: { body: fact } }));
			fact = '';
			await load();
		} catch (err) {
			error = errorText(err, m.as_error());
		}
	}
	async function forget(id: string) {
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/ai/memories/{id}', { params: { path: { ws: slug, id } } }));
			await load();
		} catch (err) {
			toast.error(errorText(err, m.as_error()));
		}
	}
</script>

<section class="space-y-3 text-sm" data-testid="memories">
		<h2 class="font-medium">{m.as_memories()}</h2>
		<form class="flex gap-2" onsubmit={remember}><input class="h-9 min-w-0 flex-1 rounded-md border bg-background px-3" bind:value={fact} placeholder={m.as_memory_placeholder()} aria-label={m.as_memories()} maxlength="500" /><button class="h-9 rounded-md border px-3 hover:bg-foreground/[.04]">{m.as_add_memory()}</button></form>
		{#if memories.length === 0}<p class="text-muted-foreground">{m.as_no_memories()}</p>{:else}
			<ul class="divide-y rounded-lg border">{#each memories as x (x.id)}<li class="flex items-center gap-3 px-3 py-2"><span class="min-w-0 flex-1">{x.body}</span><button class="text-xs text-destructive hover:underline" aria-label={m.as_forget({ body: x.body })} onclick={() => forget(x.id)}><XIcon class="size-3.5" aria-hidden="true" /></button></li>{/each}</ul>
		{/if}
	</section>
{#if error}<p role="alert" class="text-sm text-destructive">{error}</p>{/if}
