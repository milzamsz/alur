<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { onLive } from '#lib/live.svelte';
	import { debounced } from '#lib/live.svelte';
	import { loadMembers } from '#lib/members.svelte';
	import { toast } from 'svelte-sonner';
	import type { components } from '#lib/api/schema';
	import LinkIcon from '@lucide/svelte/icons/link-2';
	import XIcon from '@lucide/svelte/icons/x';

	type ItemLink = components['schemas']['ItemLink'];
	type Activity = components['schemas']['ItemActivity'];

	// 'links' is the links alone, 'activity' the history: a wide item shows the links in its properties sidebar.
	let { slug, ref, seq, canEdit, part = 'all' }: { slug: string; ref: string; seq: number; canEdit: boolean; part?: 'all' | 'links' | 'activity' } = $props();
	const path = $derived({ ws: slug, ref, seq });

	let links = $state<ItemLink[]>([]);
	let activity = $state<Activity[]>([]);
	let title = $state('');
	let url = $state('');
	let error = $state('');
	let busy = $state(false);

	async function load() {
		try {
			const [l, a] = await Promise.all([
				ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/links', { params: { path } })),
				ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/activity', { params: { path } }))
			]);
			links = l.items;
			activity = a.items;
		} catch (e) {
			toast.error(errorText(e));
		}
	}
	$effect(() => {
		void path;
		load();
		void loadMembers(slug);
	});
	// somebody else changed the item: the history is what they just did
	const soon = debounced(load);
	$effect(() => onLive((e) => (/^(work_item|comment)\./.test(e.type) || e.type === 'resync') && soon()));

	async function add(e: Event) {
		e.preventDefault();
		if (busy || !url.trim()) return;
		busy = true;
		error = '';
		try {
			links = [...links, await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/links', { params: { path }, body: { title: title.trim() || undefined, url: url.trim() } }))];
			title = url = '';
		} catch (err) {
			error = errorText(err, m.links_error());
		} finally {
			busy = false;
		}
	}
	async function remove(l: ItemLink) {
		const before = links;
		links = links.filter((x) => x.id !== l.id);
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/links/{id}', { params: { path: { ...path, id: l.id } } }));
		} catch (err) {
			links = before;
			toast.error(errorText(err));
		}
	}

	const when = (iso: string) => new Date(iso).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
	function text(a: Activity): string {
		const o = a.old || m.act_nothing();
		const n = a.new || m.act_nothing();
		switch (a.field) {
			case 'created':
				return m.act_created();
			case 'title':
				return m.act_title({ old: a.old, new: a.new });
			case 'state':
				return m.act_state({ old: o, new: n });
			case 'priority':
				return m.act_priority({ old: o, new: n });
			case 'start_date':
				return a.new ? m.act_start({ date: a.new }) : m.act_start_cleared();
			case 'due_date':
				return a.new ? m.act_due({ date: a.new }) : m.act_due_cleared();
			case 'parent':
				return a.new ? m.act_parent({ key: a.new }) : m.act_parent_cleared();
			case 'assignee':
				return a.new ? m.act_assigned({ name: a.new }) : m.act_unassigned({ name: a.old });
			case 'type':
				return a.new ? (a.old ? m.act_type({ old: a.old, new: a.new }) : m.act_type_set({ new: a.new })) : m.act_type_cleared();
			case 'estimate':
				return a.new ? (a.old ? m.act_estimate({ old: a.old, new: a.new }) : m.act_estimate_set({ new: a.new })) : m.act_estimate_cleared();
			case 'archived':
				return m.act_archived();
			case 'restored':
				return m.act_restored();
			case 'label':
				return a.new ? m.act_label_added({ name: a.new }) : m.act_label_removed({ name: a.old });
			case 'page':
				return a.new ? m.act_page_linked({ title: a.new }) : m.act_page_unlinked({ title: a.old });
			case 'criterion':
				return a.new ? m.act_criterion_done({ text: a.new }) : m.act_criterion_undone({ text: a.old });
			case 'cycle':
				return a.new ? m.act_cycle_set({ name: a.new }) : m.act_cycle_cleared({ name: a.old });
			default:
				return a.field;
		}
	}
</script>

{#if part !== 'activity'}
<section class="space-y-2" aria-labelledby="x-links" data-testid="item-links">
	<h3 id="x-links" class="text-sm font-medium">{m.links_title()}</h3>
	{#if links.length}
		<ul class="space-y-1">
			{#each links as l (l.id)}
				<li class="group flex items-center gap-2 rounded-md border px-2 py-1.5 text-sm">
					<LinkIcon class="size-3.5 shrink-0 text-muted-foreground" />
					<a class="min-w-0 flex-1 truncate hover:underline" href={l.url} target="_blank" rel="noopener noreferrer" title={l.url}>{l.title}</a>
					{#if canEdit}
						<button class="rounded p-0.5 text-muted-foreground opacity-0 hover:bg-accent group-hover:opacity-100 focus-visible:opacity-100" aria-label={m.links_remove({ title: l.title })} onclick={() => remove(l)}><XIcon class="size-3.5" /></button>
					{/if}
				</li>
			{/each}
		</ul>
	{:else if !canEdit}
		<p class="text-sm text-muted-foreground">{m.links_none()}</p>
	{/if}
	{#if canEdit}
		<form class="flex flex-wrap items-start gap-2" onsubmit={add}>
			<input class="h-8 min-w-0 flex-1 {part === 'links' ? 'basis-full' : 'basis-40'} rounded-md border bg-background px-2 text-sm" placeholder={m.links_url_placeholder()} aria-label={m.links_url()} bind:value={url} aria-invalid={error ? true : undefined} />
			<input class="h-8 min-w-0 flex-1 basis-32 rounded-md border bg-background px-2 text-sm" placeholder={m.links_title_placeholder()} aria-label={m.links_title_label()} bind:value={title} />
			<button class="h-8 shrink-0 whitespace-nowrap rounded-md border px-3 text-sm hover:bg-accent disabled:opacity-50" disabled={busy || !url.trim()}>{m.links_add()}</button>
		</form>
		{#if error}<p class="text-xs text-red-700 dark:text-red-400" role="alert">{error}</p>{/if}
	{/if}
</section>
{/if}

{#if part !== 'links'}
<section class="space-y-2" aria-labelledby="x-act" data-testid="item-activity">
	<h3 id="x-act" class="text-sm font-medium">{m.act_heading()}</h3>
	<ol class="space-y-1.5 text-sm">
		{#each activity as a (a.id)}
			<li class="flex flex-wrap items-baseline gap-x-1.5 text-muted-foreground">
				<span class="font-medium text-foreground">{a.actor || m.act_someone()}</span>
				<span>{text(a)}</span>
				<time class="ml-auto text-xs" datetime={a.created_at}>{when(a.created_at)}</time>
			</li>
		{/each}
	</ol>
</section>
{/if}
