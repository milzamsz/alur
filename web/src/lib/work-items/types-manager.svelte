<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { toast } from 'svelte-sonner';
	import type { components } from '#lib/api/schema';

	type ItemType = components['schemas']['ItemType'];
	let { slug, ref, canManage }: { slug: string; ref: string; canManage: boolean } = $props();
	const path = $derived({ ws: slug, ref });

	let items = $state<ItemType[]>([]);
	let name = $state('');
	let icon = $state('');
	let error = $state('');
	let busy = $state(false);

	$effect(() => {
		let gone = false;
		ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/types', { params: { path } }))
			.then((r) => !gone && (items = r.items))
			.catch(() => undefined);
		return () => (gone = true);
	});

	async function add(e: Event) {
		e.preventDefault();
		if (busy || !name.trim()) return;
		busy = true;
		error = '';
		try {
			items = [...items, await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/types', { params: { path }, body: { name, icon } }))];
			name = icon = '';
		} catch (err) {
			error = errorText(err, m.types_error());
		} finally {
			busy = false;
		}
	}
	async function remove(t: ItemType) {
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/types/{id}', { params: { path: { ...path, id: t.id } } }));
			items = items.filter((x) => x.id !== t.id);
		} catch (err) {
			toast.error(errorText(err, m.types_error()));
		}
	}
</script>

<section aria-labelledby="types" data-testid="types">
	<h2 id="types" class="mb-1 text-sm font-medium">{m.types_title()}</h2>
	<p class="mb-3 text-xs text-muted-foreground">{m.types_note()}</p>
	{#if items.length === 0}
		<p class="text-sm text-muted-foreground">{m.types_none()}</p>
	{:else}
		<ul class="divide-y rounded-lg border">
			{#each items as t (t.id)}
				<li class="flex items-center gap-3 px-4 py-2 text-sm">
					<span class="w-6 text-center" aria-hidden="true">{t.icon}</span>
					<span class="flex-1 font-medium">{t.name}</span>
					{#if canManage}<button class="text-xs text-muted-foreground hover:text-destructive" aria-label={m.types_delete({ name: t.name })} onclick={() => remove(t)}>{m.ps_delete()}</button>{/if}
				</li>
			{/each}
		</ul>
	{/if}
	{#if canManage}
		<form class="mt-3 flex flex-wrap items-center gap-2" onsubmit={add}>
			<input class="h-8 w-16 rounded-md border bg-background px-2 text-center text-sm" aria-label={m.types_icon()} placeholder={m.types_icon_ph()} maxlength="8" bind:value={icon} />
			<input class="h-8 w-48 rounded-md border bg-background px-2 text-sm" aria-label={m.types_name()} placeholder={m.types_name_ph()} maxlength="40" bind:value={name} />
			<button class="h-8 rounded-md border px-3 text-sm hover:bg-foreground/5 disabled:opacity-50" disabled={busy || !name.trim()}>{m.types_add()}</button>
			{#if error}<p class="basis-full text-xs text-destructive" role="alert">{error}</p>{/if}
		</form>
	{/if}
</section>
