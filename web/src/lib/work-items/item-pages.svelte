<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { m } from '#lib/paraglide/messages.js';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { onLive, debounced } from '#lib/live.svelte';
	import type { components } from '#lib/api/schema';
	import FileTextIcon from '@lucide/svelte/icons/file-text';
	import XIcon from '@lucide/svelte/icons/x';

	type ItemPage = components['schemas']['ItemPage'];
	type Candidate = { id: string; title: string; project: string | null };

	// The pages linked to a work item, with unlink (the page itself stays) and, for people who can edit, a searchable list of
	// the pages of the item's project and of the wiki to link one more. Used in the item's detail and in the pages menu.
	let { slug, ref, seq, canEdit, changed, autofocus = false }: { slug: string; ref: string; seq: number; canEdit: boolean; changed?: (count: number) => void; autofocus?: boolean } = $props();
	const path = $derived({ ws: slug, ref, seq });

	let linked = $state<ItemPage[]>([]);
	let loading = $state(true);
	let failed = $state(false);
	let query = $state('');
	let candidates = $state<Candidate[] | null>(null);
	let picking = $state(false);
	let busy = $state('');
	let error = $state('');

	const href = (p: { id: string; project: string | null }) => (p.project ? `/app/${slug}/projects/${p.project}/pages?page=${p.id}` : `/app/${slug}/wiki?page=${p.id}`);

	async function load() {
		try {
			linked = (await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/pages', { params: { path } }))).items;
			failed = false;
			changed?.(linked.length);
		} catch (e) {
			failed = true;
			toast.error(errorText(e, m.wip_load_error()));
		} finally {
			loading = false;
		}
	}
	$effect(() => {
		void path;
		loading = true;
		load();
		candidates = null;
	});
	const soon = debounced(load);
	$effect(() => onLive((e) => (e.type === 'work_item.updated' || e.type === 'page.deleted' || e.type === 'resync') && soon()));

	// The pages one may link: those of the project and of the wiki. A person who cannot read the wiki simply sees the project's.
	async function loadCandidates() {
		picking = true;
		error = '';
		const [proj, wiki] = await Promise.all([
			ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/pages', { params: { path: { ws: slug, ref } } })).catch(() => null),
			ok(client.GET('/api/v2/workspaces/{ws}/wiki/pages', { params: { path: { ws: slug } } })).catch(() => null)
		]);
		if (!proj && !wiki) error = m.wip_candidates_error();
		candidates = [...(proj?.items ?? []).map((p) => ({ id: p.id, title: p.title, project: ref })), ...(wiki?.items ?? []).map((p) => ({ id: p.id, title: p.title, project: null }))];
		picking = false;
	}
	$effect(() => {
		if (canEdit && candidates === null && !picking && !loading) void loadCandidates();
	});

	const shown = $derived.by(() => {
		const have = new Set(linked.map((l) => l.page_id));
		const q = query.trim().toLowerCase();
		return (candidates ?? []).filter((c) => !have.has(c.id) && (!q || c.title.toLowerCase().includes(q))).slice(0, 30);
	});

	async function link(c: Candidate) {
		if (busy) return;
		busy = c.id;
		try {
			const l = await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/pages', { params: { path }, body: { page_id: c.id } }));
			if (!linked.some((x) => x.page_id === l.page_id)) linked = [...linked, l];
			changed?.(linked.length);
			toast.success(m.wip_linked({ title: c.title }));
		} catch (e) {
			toast.error(errorText(e, m.wip_link_error()));
		} finally {
			busy = '';
		}
	}
	async function unlink(l: ItemPage) {
		if (busy) return;
		busy = l.page_id;
		const before = linked;
		linked = linked.filter((x) => x.page_id !== l.page_id);
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/pages/{page_id}', { params: { path: { ...path, page_id: l.page_id } } }));
			changed?.(linked.length);
			toast.success(m.wip_unlinked({ title: l.title }), { action: canEdit ? { label: m.wip_undo(), onClick: () => void relink(l) } : undefined });
		} catch (e) {
			linked = before;
			toast.error(errorText(e, m.wip_unlink_error()));
		} finally {
			busy = '';
		}
	}
	async function relink(l: ItemPage) {
		await link({ id: l.page_id, title: l.title, project: l.project });
	}
</script>

<section class="space-y-2" aria-labelledby="wip-h" data-testid="item-pages-section">
	<h3 id="wip-h" class="text-sm font-medium">{m.wip_title()}</h3>
	{#if loading}
		<p class="text-sm text-muted-foreground" role="status">{m.common_loading()}</p>
	{:else if failed}
		<p class="text-sm text-red-700 dark:text-red-400" role="alert">{m.wip_load_error()} <button type="button" class="underline" onclick={load}>{m.wip_retry()}</button></p>
	{:else if linked.length === 0}
		<p class="text-sm text-muted-foreground" data-testid="item-pages-empty">{m.pg_none()}</p>
	{:else}
		<ul class="space-y-1" data-testid="item-pages-list">
			{#each linked as l (l.page_id)}
				<li class="group flex items-center gap-2 rounded-md border px-2 py-1.5 text-sm">
					<FileTextIcon class="size-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
					<a class="min-w-0 flex-1 truncate hover:underline" href={href({ id: l.page_id, project: l.project })} aria-label={m.wip_open({ title: l.title })}>{l.title}</a>
					{#if l.archived}<span class="shrink-0 rounded-full border px-1.5 text-xs text-muted-foreground">{m.wip_archived()}</span>{/if}
					{#if canEdit}
						<button type="button" class="rounded p-0.5 text-muted-foreground hover:bg-accent focus-visible:opacity-100 sm:opacity-0 sm:group-hover:opacity-100" aria-label={m.wip_unlink({ title: l.title })} title={m.wip_unlink_hint()} disabled={busy === l.page_id} onclick={() => unlink(l)}><XIcon class="size-3.5" aria-hidden="true" /></button>
					{/if}
				</li>
			{/each}
		</ul>
	{/if}
	{#if canEdit && !loading && !failed}
		<div class="space-y-1.5" data-testid="item-pages-link">
			<!-- svelte-ignore a11y_autofocus -->
			<input type="search" class="h-8 w-full rounded-md border bg-background px-2 text-sm" placeholder={m.wip_search()} aria-label={m.wip_search()} bind:value={query} {autofocus} />
			{#if picking}
				<p class="text-xs text-muted-foreground" role="status">{m.common_loading()}</p>
			{:else if error}
				<p class="text-xs text-red-700 dark:text-red-400" role="alert">{error} <button type="button" class="underline" onclick={loadCandidates}>{m.wip_retry()}</button></p>
			{:else if shown.length === 0}
				<p class="text-xs text-muted-foreground">{m.wip_no_match()}</p>
			{:else}
				<ul class="max-h-48 space-y-0.5 overflow-y-auto" aria-label={m.wip_candidates()}>
					{#each shown as c (c.id)}
						<li>
							<button type="button" class="flex w-full items-center gap-2 rounded-md px-2 py-1 text-left text-sm hover:bg-accent disabled:opacity-50" disabled={busy === c.id} onclick={() => link(c)}>
								<FileTextIcon class="size-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
								<span class="min-w-0 flex-1 truncate">{c.title}</span>
								<span class="shrink-0 text-xs text-muted-foreground">{c.project ?? m.pg_wiki()}</span>
							</button>
						</li>
					{/each}
				</ul>
			{/if}
		</div>
	{/if}
</section>
