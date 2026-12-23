<script lang="ts">
	import { confirmDialog } from '#lib/confirm.svelte';
	import XIcon from '@lucide/svelte/icons/x';
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { session } from '#lib/session.svelte';
	import { toast } from 'svelte-sonner';

	const slug = $derived(page.params.ws ?? '');
	const staff = $derived(['owner', 'admin'].includes(session.workspaces.find((w) => w.slug === slug)?.role ?? ''));
	let labels = $state<{ label: string; count: number }[]>([]);
	let loaded = $state(false);
	let editing = $state<string | null>(null);
	let draft = $state('');

	async function load() {
		try {
			labels = (await ok(client.GET('/api/v2/workspaces/{ws}/wiki/labels', { params: { path: { ws: slug } } }))).items;
		} catch {
			labels = [];
		} finally {
			loaded = true;
		}
	}
	$effect(() => {
		if (staff) load();
	});
	async function rename(e: Event) {
		e.preventDefault();
		if (editing === null) return;
		try {
			await ok(client.PUT('/api/v2/workspaces/{ws}/wiki/labels/{name}', { params: { path: { ws: slug, name: editing } }, body: { name: draft } }));
			editing = null;
			await load();
		} catch (err) {
			toast.error(errorText(err, m.wl_error()));
		}
	}
	async function remove(label: string) {
		if (!(await confirmDialog({ title: m.wl_confirm_delete({ label }), action: m.confirm_delete() }))) return;
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/wiki/labels/{name}', { params: { path: { ws: slug, name: label } } }));
			await load();
		} catch (err) {
			toast.error(errorText(err, m.wl_error()));
		}
	}
</script>

<svelte:head><title>{m.wl_title()}</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-2xl space-y-5 px-6 py-8">
		<div>
			<h1 class="text-sm font-medium">{m.wl_title()}</h1>
			<p class="mt-1 text-xs text-muted-foreground">{staff ? m.wl_hint() : m.wl_admin_only()}</p>
		</div>
		{#if staff && loaded}
			{#if labels.length === 0}
				<div class="rounded-lg border p-10 text-center"><p class="text-sm font-medium">{m.wl_none()}</p><p class="mt-1 text-sm text-muted-foreground">{m.wl_none_hint()}</p></div>
			{:else}
				<ul class="divide-y rounded-lg border text-sm" data-testid="wiki-labels">
					{#each labels as l (l.label)}
						<li class="flex items-center gap-3 px-4 py-2.5">
							{#if editing === l.label}
								<form class="flex min-w-0 flex-1 gap-2" onsubmit={rename}>
									<input class="h-8 min-w-0 flex-1 rounded-md border bg-background px-2" aria-label={m.wl_new_name()} bind:value={draft} maxlength="30" />
									<button class="h-8 rounded-md bg-primary px-3 text-primary-foreground">{m.wl_save()}</button>
									<button type="button" class="h-8 rounded-md px-3 hover:bg-foreground/5" onclick={() => (editing = null)}>{m.wl_cancel()}</button>
								</form>
							{:else}
								<span class="min-w-0 flex-1 truncate font-medium">{l.label}</span>
								<span class="text-xs text-muted-foreground">{m.wl_pages({ count: l.count })}</span>
								<button class="text-xs hover:underline" aria-label={m.wl_rename({ label: l.label })} onclick={() => ((editing = l.label), (draft = l.label))}>{m.wl_rename_button()}</button>
								<button class="text-xs text-destructive hover:underline" aria-label={m.wl_delete({ label: l.label })} onclick={() => remove(l.label)}><XIcon class="size-3.5" aria-hidden="true" /></button>
							{/if}
						</li>
					{/each}
				</ul>
			{/if}
		{/if}
	</div>
</div>
