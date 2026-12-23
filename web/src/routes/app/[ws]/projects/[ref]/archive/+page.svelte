<script lang="ts">
	import ListSkeleton from '#lib/components/list-skeleton.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { workspace } from '#lib/workspace.svelte';
	import { toast } from 'svelte-sonner';
	import type { components } from '#lib/api/schema';

	type Kept = components['schemas']['KeptWorkItem'];
	const slug = $derived(page.params.ws ?? '');
	const ref = $derived(page.params.ref ?? '');
	const project = $derived(workspace.projects.find((p) => p.identifier === ref.toUpperCase()));
	const canEdit = $derived(project?.role !== 'viewer' && project?.role !== 'commenter');
	let archived = $state<Kept[]>([]);
	let trashed = $state<Kept[]>([]);
	let loading = $state(true);
	let failed = $state('');

	async function load() {
		try {
			const [a, t] = await Promise.all([
				ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/archive/work-items', { params: { path: { ws: slug, ref } } })),
				ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/trash/work-items', { params: { path: { ws: slug, ref } } }))
			]);
			archived = a.items;
			trashed = t.items;
			failed = '';
		} catch (e) {
			failed = errorText(e, m.ar_error());
		} finally {
			loading = false;
		}
	}
	$effect(() => {
		void `${slug}/${ref}`;
		load();
	});

	const when = (iso: string | null) => (iso ? new Date(iso).toLocaleDateString(undefined, { dateStyle: 'medium' }) : '');

	async function restoreArchived(it: Kept) {
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/archive', { params: { path: { ws: slug, ref, seq: it.sequence } } }));
			archived = archived.filter((x) => x.id !== it.id);
			toast.success(m.ar_restored({ identifier: it.identifier }));
		} catch (e) {
			toast.error(errorText(e, m.ar_error_action()));
		}
	}
	async function restoreTrashed(it: Kept) {
		try {
			await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/trash/work-items/{id}/restore', { params: { path: { ws: slug, ref, id: it.id } } }));
			trashed = trashed.filter((x) => x.id !== it.id);
			toast.success(m.ar_restored({ identifier: it.identifier }));
		} catch (e) {
			toast.error(errorText(e, m.ar_error_action()));
		}
	}
	async function purge(it: Kept) {
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/trash/work-items/{id}', { params: { path: { ws: slug, ref, id: it.id } } }));
			trashed = trashed.filter((x) => x.id !== it.id);
			toast.success(m.ar_removed());
		} catch (e) {
			toast.error(errorText(e, m.ar_error_action()));
		}
	}
</script>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-4xl space-y-10 p-6">
		{#if loading}
			<ListSkeleton />
		{:else if failed}
			<p role="alert" class="text-sm">{failed}</p>
		{:else}
			<section class="space-y-3" aria-labelledby="ar-a" data-testid="archived">
				<h2 id="ar-a" class="text-sm font-medium">{m.ar_archived()} <span class="text-muted-foreground">{archived.length}</span></h2>
				{#if archived.length === 0}
					<p class="text-sm text-muted-foreground">{m.ar_none_archived()}</p>
				{:else}
					<ul class="divide-y rounded-lg border">
						{#each archived as it (it.id)}
							<li class="flex items-center gap-3 px-3 py-2 text-sm">
								<span class="w-20 shrink-0 text-xs text-muted-foreground">{it.identifier}</span>
								<span class="min-w-0 flex-1 truncate">{it.title}</span>
								<span class="text-xs text-muted-foreground max-md:hidden">{m.ar_archived_on({ date: when(it.archived_at) })}</span>
								{#if canEdit}<button class="h-7 rounded-md border px-2 text-xs hover:bg-accent" aria-label="{m.ar_restore()} {it.identifier}" onclick={() => restoreArchived(it)}>{m.ar_restore()}</button>{/if}
							</li>
						{/each}
					</ul>
				{/if}
			</section>

			<section class="space-y-3" aria-labelledby="ar-t" data-testid="trashed">
				<h2 id="ar-t" class="text-sm font-medium">{m.ar_trash()} <span class="text-muted-foreground">{trashed.length}</span></h2>
				<p class="text-sm text-muted-foreground">{m.ar_trash_note()}</p>
				{#if trashed.length === 0}
					<p class="text-sm text-muted-foreground">{m.ar_none_trash()}</p>
				{:else}
					<ul class="divide-y rounded-lg border">
						{#each trashed as it (it.id)}
							<li class="flex items-center gap-3 px-3 py-2 text-sm">
								<span class="w-20 shrink-0 text-xs text-muted-foreground">{it.identifier}</span>
								<span class="min-w-0 flex-1 truncate">{it.title}</span>
								<span class="text-xs text-muted-foreground max-md:hidden">{m.ar_deleted_on({ date: when(it.deleted_at) })}</span>
								{#if canEdit}
									<button class="h-7 rounded-md border px-2 text-xs hover:bg-accent" aria-label="{m.ar_restore()} {it.identifier}" onclick={() => restoreTrashed(it)}>{m.ar_restore()}</button>
									<button class="h-7 rounded-md border px-2 text-xs text-red-700 hover:bg-accent dark:text-red-400" aria-label="{m.ar_delete_forever()} {it.identifier}" onclick={() => purge(it)}>{m.ar_delete_forever()}</button>
								{/if}
							</li>
						{/each}
					</ul>
				{/if}
			</section>
		{/if}
	</div>
</div>

<svelte:head>
	<title>{m.title_archive()}</title>
</svelte:head>
