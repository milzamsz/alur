<script lang="ts">
	import XIcon from '@lucide/svelte/icons/x';
	import MultiPick from '#lib/pickers/multi-pick.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { session } from '#lib/session.svelte';
	import { onLive } from '#lib/live.svelte';
	import type { components } from '#lib/api/schema';
	import { toast } from 'svelte-sonner';
	import DocumentEditor from '#lib/editor/document-editor.svelte';
	import { fileStore } from '#lib/files/store.svelte';
	import UploadProgress from '#lib/files/upload-progress.svelte';
	import { isRaster } from '#lib/files/kind';
	import MarkdownView from '#lib/markdown-view.svelte';
	import ReactionBar from './reaction-bar.svelte';

	type Label = components['schemas']['Label'];
	type Comment = components['schemas']['Comment'];
	type Relation = components['schemas']['Relation'];

	// 'sidebar' is the labels and relations alone, 'main' the comments: a wide item shows the first in its properties sidebar.
	let { slug, ref, seq, identifier, canEdit, canComment, part = 'all' }: { slug: string; ref: string; seq: number; identifier: string; canEdit: boolean; canComment: boolean; part?: 'all' | 'sidebar' | 'main' } = $props();
	const path = $derived({ ws: slug, ref, seq });
	// The files of this item, shared with the Files list: a link to a file that is not in it shows "File removed".
	const store = $derived(fileStore({ kind: 'item', ws: slug, ref, seq }));
	type Inserter = { insertFiles: (items: { name: string; url: string; image?: boolean }[], position?: number) => boolean };
	let newEditor = $state<Inserter>();
	let editEditor = $state<Inserter>();
	const drop = (editor: () => Inserter | undefined) => async (list: File[], position?: number) => {
		const done = await store.upload(list, true);
		if (done.length) editor()?.insertFiles(done.map((f) => ({ name: f.name, url: f.url, image: isRaster({ name: f.name, type: f.type }) })), position);
	};

	let labels = $state<Label[]>([]);
	let chosen = $state<string[]>([]);
	let comments = $state<Comment[]>([]);
	let relations = $state<Relation[]>([]);
	let names = $state<Record<string, string>>({});
	let people = $state<components['schemas']['Member'][]>([]);
	let newLabel = $state('');
	let body = $state('');
	let editing = $state<string | null>(null);
	let editBody = $state('');
	let relType = $state<'blocks' | 'blocked_by' | 'relates_to' | 'duplicates'>('relates_to');
	let relTarget = $state('');
	let busy = $state(false);

	async function load() {
		try {
			const [l, mine, c, r] = await Promise.all([
				ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/labels', { params: { path: { ws: slug, ref } } })),
				ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/labels', { params: { path } })),
				ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/comments', { params: { path } })),
				ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/relations', { params: { path } }))
			]);
			labels = l.items;
			chosen = mine.label_ids;
			comments = c.items;
			relations = r.items;
		} catch (e) {
			toast.error(errorText(e));
		}
	}
	async function loadNames() {
		try {
			const list = (await ok(client.GET('/api/v2/workspaces/{ws}/members', { params: { path: { ws: slug } } }))).items;
			names = Object.fromEntries(list.map((x) => [x.user_id, x.name || x.email]));
			people = list;
		} catch {
			names = {};
			people = []; // guests do not see the list; their comments read "someone"
		}
	}
	// load again when another item opens
	$effect(() => {
		void `${slug}/${ref}/${seq}`;
		load();
		loadNames();
	});
	// and when someone else comments
	$effect(() => onLive((e) => e.type.startsWith('comment.') && load()));

	async function run(f: () => Promise<unknown>) {
		busy = true;
		try {
			await f();
		} catch (e) {
			toast.error(errorText(e));
		} finally {
			busy = false;
		}
	}
	const setLabels = (next: string[]) =>
		run(async () => {
			chosen = (await ok(client.PUT('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/labels', { params: { path }, body: { label_ids: next } }))).label_ids;
		});
	const addLabel = () =>
		run(async () => {
			const name = newLabel.trim();
			if (!name) return;
			const l = await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/labels', { params: { path: { ws: slug, ref } }, body: { name, color: '#64748b' } }));
			const next = [...chosen, l.id];
			labels = [...labels, l];
			chosen = next; // it shows ticked from the start; the server's answer replaces it
			newLabel = '';
			chosen = (await ok(client.PUT('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/labels', { params: { path }, body: { label_ids: next } }))).label_ids;
		});
	let composer = $state(0);
	const post = () =>
		run(async () => {
			if (!body.trim()) return;
			const c = await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/comments', { params: { path }, body: { body: body.trim() } }));
			comments = [...comments, c];
			body = '';
			void store.load(); // the server keeps the files its texts link to
			composer++; // a fresh editor: the old one still holds the text
		});
	const saveEdit = (id: string) =>
		run(async () => {
			const c = await ok(client.PATCH('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/comments/{id}', { params: { path: { ...path, id } }, body: { body: editBody.trim() } }));
			comments = comments.map((x) => (x.id === id ? c : x));
			editing = null;
			void store.load();
		});
	const del = (id: string) =>
		run(async () => {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/comments/{id}', { params: { path: { ...path, id } } }));
			comments = comments.filter((x) => x.id !== id);
			void store.load();
		});
	const addRelation = () =>
		run(async () => {
			const target = relTarget.trim().toUpperCase();
			if (!target) return;
			await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/relations', { params: { path }, body: { target, type: relType } }));
			relTarget = '';
			relations = (await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/relations', { params: { path } }))).items;
		});
	const removeRelation = (target: string) =>
		run(async () => {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/relations', { params: { path, query: { target } } }));
			relations = relations.filter((r) => r.identifier !== target);
		});
	const relationName = (t: Relation['type']) =>
		({ blocks: m.rel_blocks(), blocked_by: m.rel_blocked_by(), relates_to: m.rel_relates_to(), duplicates: m.rel_duplicates(), duplicated_by: m.rel_duplicated_by() })[t];
	const when = (iso: string) => new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(iso));
	const who = (id: string) => (id === session.me?.id ? m.common_you() : (names[id] ?? m.comment_someone()));
</script>

{#if part !== 'main'}
<section class="space-y-2" aria-labelledby="x-labels" data-testid="item-labels">
	<h3 id="x-labels" class="text-sm font-medium">{m.labels_title()}</h3>
	<MultiPick options={labels.map((label) => ({ id: label.id, label: label.name, color: label.color }))} selected={chosen} disabled={!canEdit || busy} label={m.labels_title()} placeholder={m.cw_add_labels()} emptyMessage={m.labels_none()} removeLabel={(name) => m.cw_remove({ name })} onchange={setLabels} />
	{#if canEdit}
		<form class="flex gap-2" onsubmit={(e) => (e.preventDefault(), addLabel())}>
			<input class="h-8 min-w-0 flex-1 rounded-md border bg-transparent px-2 text-sm" aria-label={m.labels_new()} placeholder={m.labels_new()} maxlength="50" bind:value={newLabel} />
			<button class="h-8 shrink-0 whitespace-nowrap rounded-md border px-3 text-sm hover:bg-accent disabled:opacity-50" disabled={busy || !newLabel.trim()}>{m.labels_add()}</button>
		</form>
	{/if}
</section>

<section class="space-y-2" aria-labelledby="x-rel" data-testid="item-relations">
	<h3 id="x-rel" class="text-sm font-medium">{m.rel_title()}</h3>
	<ul class="space-y-1">
		{#each relations as r (r.identifier + r.type)}
			<li class="flex items-center gap-2 text-sm">
				<span class="w-32 shrink-0 text-xs text-muted-foreground">{relationName(r.type)}</span>
				<span class="text-xs text-muted-foreground">{r.identifier}</span>
				<span class="min-w-0 flex-1 truncate">{r.title}</span>
				{#if canEdit}<button class="rounded px-1.5 text-xs text-muted-foreground hover:bg-accent" aria-label={m.rel_remove({ identifier: r.identifier })} onclick={() => removeRelation(r.identifier)}><XIcon class="size-3.5" aria-hidden="true" /></button>{/if}
			</li>
		{:else}
			<li class="text-xs text-muted-foreground">{m.rel_none()}</li>
		{/each}
	</ul>
	{#if canEdit}
		<form class="flex flex-wrap gap-2" onsubmit={(e) => (e.preventDefault(), addRelation())}>
			<select class="h-8 rounded-md border bg-background px-2 text-sm {part === 'sidebar' ? 'w-full' : ''}" aria-label={m.rel_type()} bind:value={relType}>
				<option value="relates_to">{m.rel_relates_to()}</option>
				<option value="blocks">{m.rel_blocks()}</option>
				<option value="blocked_by">{m.rel_blocked_by()}</option>
				<option value="duplicates">{m.rel_duplicates()}</option>
			</select>
			<input class="h-8 min-w-0 flex-1 basis-24 rounded-md border bg-transparent px-2 text-sm" aria-label={m.rel_target()} placeholder={identifier.replace(/-\d+$/, '-12')} bind:value={relTarget} />
			<button class="h-8 shrink-0 whitespace-nowrap rounded-md border px-3 text-sm hover:bg-accent disabled:opacity-50" disabled={busy || !relTarget.trim()}>{m.rel_add()}</button>
		</form>
	{/if}
</section>
{/if}

{#if part !== 'sidebar'}
<section class="space-y-2" aria-labelledby="x-com" data-testid="item-comments">
	<h3 id="x-com" class="text-sm font-medium">{m.comment_title({ count: comments.length })}</h3>
	<ul class="space-y-3">
		{#each comments as c (c.id)}
			<li class="rounded-md border p-3 text-sm">
				<div class="mb-1 flex items-center gap-2 text-xs text-muted-foreground">
					<span class="font-medium text-foreground">{who(c.author_id)}</span>
					<time datetime={c.created_at}>{when(c.created_at)}</time>
					{#if c.edited_at}<span>{m.comment_edited()}</span>{/if}
					{#if c.author_id === session.me?.id && editing !== c.id}
						<span class="ml-auto flex gap-1">
							<button class="rounded px-1.5 hover:bg-accent" onclick={() => ((editing = c.id), (editBody = c.body))}>{m.comment_edit()}</button>
							<button class="rounded px-1.5 hover:bg-accent" onclick={() => del(c.id)}>{m.comment_delete()}</button>
						</span>
					{/if}
				</div>
				{#if editing === c.id}
					<form class="space-y-2" onsubmit={(e) => (e.preventDefault(), saveEdit(c.id))}>
						<div class="rounded-md border p-2"><DocumentEditor bind:this={editEditor} toolbar compact {people} label={m.comment_edit()} value={editBody} oninput={(t) => (editBody = t)} files={store.loaded ? store.items : undefined} onfiles={drop(() => editEditor)} /></div>
						<div class="flex gap-2">
							<button class="h-7 rounded-md border px-3 text-xs hover:bg-accent" disabled={busy || !editBody.trim()}>{m.comment_save()}</button>
							<button type="button" class="h-7 rounded-md px-3 text-xs hover:bg-accent" onclick={() => (editing = null)}>{m.comment_cancel()}</button>
						</div>
					</form>
				{:else}
					<MarkdownView text={c.body} class="break-words" mentions />
					<div class="mt-2"><ReactionBar {slug} {ref} {seq} commentId={c.id} initial={c.reactions} canReact={canComment} /></div>
				{/if}
			</li>
		{:else}
			<li class="text-xs text-muted-foreground">{m.comment_none()}</li>
		{/each}
	</ul>
	{#if canComment}
		<form class="space-y-2" onsubmit={(e) => (e.preventDefault(), post())}>
			{#key composer}
				<div class="rounded-md border p-2" data-testid="comment-editor"><DocumentEditor bind:this={newEditor} toolbar compact {people} label={m.comment_new()} placeholder={m.comment_new()} value={body} oninput={(t) => (body = t)} files={store.loaded ? store.items : undefined} onfiles={drop(() => newEditor)} /><UploadProgress live={false} uploading={store.uploading} /></div>
			{/key}
			<button class="h-8 rounded-md border px-3 text-sm hover:bg-accent" disabled={busy || !body.trim()}>{m.comment_post()}</button>
		</form>
	{/if}
</section>
{/if}
