<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { priorities } from '#lib/types';
	import { priorityLabel } from '#lib/priority';
	import { toast } from 'svelte-sonner';
	import type { components } from '#lib/api/schema';

	type Template = components['schemas']['Template'];
	let { slug, ref, canManage }: { slug: string; ref: string; canManage: boolean } = $props();
	const path = $derived({ ws: slug, ref });

	let items = $state<Template[]>([]);
	let name = $state('');
	let title = $state('');
	let description = $state('');
	let priority = $state<(typeof priorities)[number]>('none');
	let error = $state('');
	let busy = $state(false);

	$effect(() => {
		let gone = false;
		ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/templates', { params: { path } }))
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
			const t = await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/templates', { params: { path }, body: { name, title, description, priority } }));
			items = [...items, t].sort((a, b) => a.name.localeCompare(b.name));
			name = title = description = '';
			priority = 'none';
		} catch (err) {
			error = errorText(err, m.tpl_error());
		} finally {
			busy = false;
		}
	}
	let seeding = $state(false);
	async function addStarter() {
		if (seeding) return;
		seeding = true;
		try {
			const r = await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/templates/starter', { params: { path } }));
			if (r.created.length === 0) toast.info(m.tpl_starter_none());
			else toast.success(r.skipped.length ? m.tpl_starter_some({ created: r.created.join(', '), skipped: r.skipped.join(', ') }) : m.tpl_starter_done({ created: r.created.join(', ') }));
			items = (await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/templates', { params: { path } }))).items;
		} catch (err) {
			toast.error(errorText(err, m.tpl_error()));
		} finally {
			seeding = false;
		}
	}
	async function remove(t: Template) {
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/templates/{id}', { params: { path: { ...path, id: t.id } } }));
			items = items.filter((x) => x.id !== t.id);
		} catch (err) {
			toast.error(errorText(err, m.tpl_error()));
		}
	}
</script>

<section aria-labelledby="templates" data-testid="templates">
	<h2 id="templates" class="mb-1 text-sm font-medium">{m.tpl_title()}</h2>
	<p class="mb-3 text-xs text-muted-foreground">{m.tpl_note()}</p>
	{#if canManage}<button type="button" class="mb-3 h-8 rounded-md border px-3 text-sm hover:bg-accent disabled:opacity-50" disabled={seeding} onclick={addStarter} data-testid="tpl-starter">{m.tpl_starter()}</button>{/if}
	{#if items.length === 0}
		<p class="text-sm text-muted-foreground">{m.tpl_none()}</p>
	{:else}
		<ul class="divide-y rounded-lg border">
			{#each items as t (t.id)}
				<li class="flex items-center gap-3 px-4 py-2 text-sm">
					<span class="min-w-0 flex-1">
						<span class="font-medium">{t.name}</span>
						{#if t.title}<span class="ml-2 truncate text-muted-foreground">{t.title}</span>{/if}
					</span>
					<span class="text-xs text-muted-foreground">{priorityLabel[t.priority]}</span>
					{#if canManage}<button class="text-xs text-muted-foreground hover:text-destructive" aria-label={m.tpl_delete({ name: t.name })} onclick={() => remove(t)}>{m.ps_delete()}</button>{/if}
				</li>
			{/each}
		</ul>
	{/if}
	{#if canManage}
		<form class="mt-3 space-y-2" onsubmit={add}>
			<div class="flex flex-wrap gap-2">
				<input class="h-8 w-48 rounded-md border bg-background px-2 text-sm" aria-label={m.tpl_name()} placeholder={m.tpl_name_ph()} maxlength="100" bind:value={name} />
				<input class="h-8 min-w-48 flex-1 rounded-md border bg-background px-2 text-sm" aria-label={m.cw_title_label()} placeholder={m.tpl_title_ph()} maxlength="500" bind:value={title} />
				<select class="h-8 rounded-md border bg-background px-2 text-xs" aria-label={m.tpl_priority()} bind:value={priority}>{#each priorities as p (p)}<option value={p}>{priorityLabel[p]}</option>{/each}</select>
			</div>
			<textarea class="min-h-20 w-full rounded-md border bg-background p-2 text-sm" aria-label={m.cw_desc_label()} placeholder={m.tpl_desc_ph()} bind:value={description}></textarea>
			<div class="flex items-center gap-3">
				<button class="h-8 rounded-md border px-3 text-sm hover:bg-accent disabled:opacity-50" disabled={busy || !name.trim()}>{m.tpl_add()}</button>
				{#if error}<p class="text-xs text-destructive" role="alert">{error}</p>{/if}
			</div>
		</form>
	{/if}
</section>
