<script lang="ts">
	import { confirmDialog } from '#lib/confirm.svelte';
	import XIcon from '@lucide/svelte/icons/x';
	import LibraryIcon from '@lucide/svelte/icons/library-big';
	import SearchIcon from '@lucide/svelte/icons/search';
	import SparklesIcon from '@lucide/svelte/icons/sparkles';
	import AiCompose from '#lib/slash/ai-compose.svelte';
	import ChevronLeftIcon from '@lucide/svelte/icons/chevron-left';
	import { m } from '#lib/paraglide/messages.js';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { errorText } from '#lib/errors';
	import { visit } from '#lib/recents';
	import { ApiError, client, ok } from '#lib/api';
	import type { PageFull, PageSummary, PageVersion } from '#lib/types';
	import { Button } from '#lib/components/ui/button';
	import { Input } from '#lib/components/ui/input';
	import * as Dialog from '#lib/components/ui/dialog';
	import { createForm } from '#lib/forms/form.svelte';
	import FieldError from '#lib/forms/field-error.svelte';
	import { newPage } from '#lib/forms/schemas';
	import CollabEditor from './collab-editor.svelte';
	import DocumentEditor from '#lib/editor/document-editor.svelte';
	import { Skeleton } from '#lib/components/ui/skeleton';
	import SummaryCard from './page-summary.svelte';
	import PageBacklinks from './page-backlinks.svelte';
	import ShareDialog from './share-dialog.svelte';
	import { favorites, isFavorite, toggleFavorite } from '#lib/favorites.svelte';
	import StarIcon from '@lucide/svelte/icons/star';
	import LinkIcon from '@lucide/svelte/icons/link-2';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu';
	import EllipsisIcon from '@lucide/svelte/icons/ellipsis';
	import MarkdownView from '#lib/markdown-view.svelte';
	import { fileStore } from '#lib/files/store.svelte';
	import { isRaster } from '#lib/files/kind';
	import FilesPanel from '#lib/files/files-panel.svelte';
	import ChevronRightIcon from '@lucide/svelte/icons/chevron-right';
	import FileIcon from '@lucide/svelte/icons/file-text';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import { toast } from 'svelte-sonner';
	import type { components } from '#lib/api/schema';
	import PanelLeftIcon from '@lucide/svelte/icons/panel-left';
	import HomeIcon from '@lucide/svelte/icons/house';
	import LayersIcon from '@lucide/svelte/icons/layers';
	import SmileIcon from '@lucide/svelte/icons/smile-plus';
	import { emojis } from '#lib/projects/emojis';
	import { getLocale } from '#lib/paraglide/runtime.js';

	let shareOpen = $state(false);
	let sharing = $state<{ locked: boolean; restricted: boolean } | null>(null);
	$effect(() => {
		const id = current?.id;
		sharing = null;
		if (!id) return;
		ok(client.GET('/api/v2/workspaces/{ws}/pages/{id}/sharing', { params: { path: { ws: slug, id } } })).then((s) => (sharing = s)).catch(() => undefined);
	});

	// The pages of one project, or the workspace wiki when project is empty.
	let { project = '' }: { project?: string } = $props();

	const slug = $derived(page.params.ws ?? '');
	const selected = $derived(page.url.searchParams.get('page') ?? '');

	let collab = $state<{ appendMarkdown: (markdown: string) => boolean }>();
	let plain = $state<{ appendMarkdown: (markdown: string) => void; insertFiles: (items: { name: string; url: string; image?: boolean }[], position?: number) => boolean }>();
	let plainPreview = $state(false);
	let plainSummary = $state(false);
	// The page's menu: a wider page is remembered by the browser; the rest act on the text the server holds, which is
	// what the live editor has written, so a copy or an export is never an older version.
	const WIDE_KEY = 'alur.page.wide';
	let wide = $state(false);
	try {
		wide = localStorage.getItem(WIDE_KEY) === '1';
	} catch {
		/* a browser that will not keep it starts narrow */
	}
	function setWide(v: boolean) {
		wide = v;
		try {
			localStorage.setItem(WIDE_KEY, v ? '1' : '0');
		} catch {
			/* not kept */
		}
	}
	async function freshText() {
		return (await ok(client.GET('/api/v2/workspaces/{ws}/pages/{id}', { params: { path: { ws: slug, id: current!.id } } }))).content;
	}
	async function copyLink() {
		try {
			await navigator.clipboard.writeText(`${location.origin}${project ? `/app/${slug}/projects/${project}/pages` : `/app/${slug}/wiki`}?page=${current?.id}`);
			toast.success(m.pm_link_copied());
		} catch {
			toast.error(m.pm_error());
		}
	}
	async function copyMarkdown() {
		if (!current) return;
		try {
			await navigator.clipboard.writeText(await freshText());
			toast.success(m.pm_copied());
		} catch {
			toast.error(m.pm_error());
		}
	}
	async function duplicate() {
		if (!current) return;
		try {
			const text = await freshText();
			const body = { title: m.pm_copy_title({ title: current.title || m.pg_untitled() }), parent: current.parent_id };
			const p = await ok(
				project
					? client.POST('/api/v2/workspaces/{ws}/projects/{ref}/pages', { params: { path: { ws: slug, ref: project } }, body })
					: client.POST('/api/v2/workspaces/{ws}/wiki/pages', { params: { path: { ws: slug } }, body })
			);
			if (text) await ok(client.PATCH('/api/v2/workspaces/{ws}/pages/{id}', { params: { path: { ws: slug, id: p.id } }, body: { base_version: p.version, content: text } }));
			await loadList();
			toast.success(m.pm_copy_made());
			open(p.id);
		} catch {
			toast.error(m.pm_error());
		}
	}
	async function exportMarkdown() {
		if (!current) return;
		try {
			const text = `# ${current.title}\n\n${await freshText()}\n`;
			const url = URL.createObjectURL(new Blob([text], { type: 'text/markdown' }));
			const a = document.createElement('a');
			a.href = url;
			a.download = (current.title || 'page').replace(/[^\p{L}\p{N}-]+/gu, '-') + '.md';
			a.click();
			URL.revokeObjectURL(url);
		} catch {
			toast.error(m.pm_error());
		}
	}
	// Files dropped, pasted or chosen in the plain editor go to the page and are linked at the end of the text.
	async function plainAttach(list: File[], position?: number) {
		const id = current?.id;
		if (!id) return;
		const done = await fileStore({ kind: 'page', ws: slug, id }).upload(list, true);
		if (done.length && current?.id === id) plain?.insertFiles(done.map((f) => ({ name: f.name, url: f.url, image: isRaster({ name: f.name, type: f.type }) })), position);
	}
	let pages = $state<PageSummary[]>([]);
	let activeLabel = $state('');
	let treeCollapsed = $state(false);
	let labelDraft = $state('');
	let current = $state<PageFull | null>(null);
	const plainStore = $derived(current ? fileStore({ kind: 'page', ws: slug, id: current.id }) : null);
	let title = $state('');
	let content = $state('');
	let versions = $state<PageVersion[]>([]);
	let showHistory = $state(false);
	let conflict = $state(false);
	let loading = $state(true);
	let error = $state('');
	// Live editing is off on a server that has no collaboration service: the local node editor saves through the page's Save button.
	let live = $state(true);
	let restored = $state(0); // restoring a version replaces the text: the live editor starts again from it

	// In live editing the text saves itself as it is typed, so only the title is left for the button.
	const dirty = $derived(!!current && (title !== current.title || (!live && content !== current.content)));

	// Every label in use with how many pages carry it, and the pages touched last.
	const labelCounts = $derived.by(() => {
		const c = new Map<string, number>();
		for (const p of pages) for (const l of p.labels) c.set(l, (c.get(l) ?? 0) + 1);
		return [...c.entries()].sort((a, b) => a[0].toLowerCase().localeCompare(b[0].toLowerCase()));
	});
	const recent = $derived([...pages].sort((a, b) => b.updated_at.localeCompare(a.updated_at)).slice(0, 8));
	const labelled = $derived(activeLabel ? pages.filter((p) => p.labels.includes(activeLabel)) : []);

	// Pages in tree order: each parent followed by its children, with its depth.
	const tree = $derived.by(() => {
		const byParent = new Map<string | null, PageSummary[]>();
		for (const p of pages) byParent.set(p.parent_id, [...(byParent.get(p.parent_id) ?? []), p]);
		const out: { p: PageSummary; depth: number }[] = [];
		const walk = (parent: string | null, depth: number) => {
			for (const p of byParent.get(parent) ?? []) {
				out.push({ p, depth });
				walk(p.id, depth + 1);
			}
		};
		walk(null, 0);
		// A page whose parent is archived would vanish: show it at the top.
		const shown = new Set(out.map((x) => x.p.id));
		for (const p of pages) if (!shown.has(p.id)) out.push({ p, depth: 0 });
		return out;
	});

	async function loadList() {
		try {
			pages = (
				await ok(
					project
						? client.GET('/api/v2/workspaces/{ws}/projects/{ref}/pages', { params: { path: { ws: slug, ref: project } } })
						: client.GET('/api/v2/workspaces/{ws}/wiki/pages', { params: { path: { ws: slug } } })
				)
			).items;
		} catch (e) {
			error = e instanceof ApiError && e.status === 404 ? m.pg_error_forbidden() : m.pg_error_load();
		} finally {
			loading = false;
		}
	}
	async function loadPage(id: string) {
		conflict = false;
		showHistory = false;
		live = true;
		try {
			current = await ok(client.GET('/api/v2/workspaces/{ws}/pages/{id}', { params: { path: { ws: slug, id } } }));
			title = current.title;
			content = current.content;
		} catch {
			current = null;
		}
	}
	$effect(() => {
		void [slug, project]; // reload when the workspace or the project changes
		loadList();
	});
	$effect(() => {
		if (selected) {
			loadPage(selected);
			visit(slug, 'page', selected);
		} else current = null;
	});

	const open = (id: string) => goto(`?page=${id}`);

	// A new page asks for its title in a dialog, with the same checks as every other form.
	let dialogOpen = $state(false);
	let parentOfNew = $state<string | null>(null);
	let newTitle = $state('');
	let pageTemplates = $state<components['schemas']['WorkspaceTemplate'][]>([]);
	let pageTemplateId = $state('');
	const pageForm = createForm({
		schema: newPage,
		values: () => ({ title: newTitle }),
		fallback: m.pg_error_create(),
		submit: async (v) => {
			const body = { title: v.title, parent: parentOfNew };
			const p = await ok(
				project
					? client.POST('/api/v2/workspaces/{ws}/projects/{ref}/pages', { params: { path: { ws: slug, ref: project } }, body })
					: client.POST('/api/v2/workspaces/{ws}/wiki/pages', { params: { path: { ws: slug } }, body })
			);
			// a page started from a template gets its text
			const text = (pageTemplates.find((t) => t.id === pageTemplateId)?.data as { content?: string } | undefined)?.content;
			if (text) await ok(client.PATCH('/api/v2/workspaces/{ws}/pages/{id}', { params: { path: { ws: slug, id: p.id } }, body: { base_version: p.version, content: text } }));
			dialogOpen = false;
			await loadList();
			open(p.id);
		}
	});
	function loadTemplates() {
		ok(client.GET('/api/v2/workspaces/{ws}/templates', { params: { path: { ws: slug }, query: { kind: 'page' } } }))
			.then((r) => (pageTemplates = r.items))
			.catch(() => (pageTemplates = []));
	}
	function create(parent: string | null = null) {
		parentOfNew = parent;
		newTitle = '';
		pageTemplateId = '';
		pageForm.clear();
		dialogOpen = true;
		loadTemplates();
	}
	// Library: every page of the wiki as a table, with the tabs Plane's library has.
	const view = $derived(!project && !selected && page.url.searchParams.get('view') === 'library' ? 'library' : 'home');
	let libTab = $state<'all' | 'recent' | 'favorites'>('all');
	let libQuery = $state('');
	let libSort = $state<'updated' | 'title'>('updated');
	const libRows = $derived.by(() => {
		const q = libQuery.trim().toLowerCase();
		let rows = libTab === 'favorites' ? pages.filter((p) => isFavorite('page', p.id)) : libTab === 'recent' ? recent : [...pages];
		if (q) rows = rows.filter((p) => p.title.toLowerCase().includes(q) || p.labels.some((l) => l.toLowerCase().includes(q)));
		if (libTab !== 'recent') rows = rows.sort((a, b) => (libSort === 'title' ? a.title.localeCompare(b.title) : b.updated_at.localeCompare(a.updated_at)));
		return rows;
	});
	let aiOpen = $state(false);
	// What the assistant wrote goes to the end of the page, in the live editor or the plain one.
	function aiInsert(text: string) {
		if (live) {
			if (!collab?.appendMarkdown(text)) {
				toast.error(m.pg_error_save());
				return;
			}
		} else {
			plain?.appendMarkdown(text);
			plainPreview = false;
		}
		aiOpen = false;
	}
	function insertTemplate(template: components['schemas']['WorkspaceTemplate']) {
		const text = (template.data as { content?: string }).content;
		if (!text) return;
		if (live) {
			if (!collab?.appendMarkdown(text)) toast.error(m.pg_error_save());
		} else {
			plain?.appendMarkdown(text);
			plainPreview = false;
		}
	}

	// shortcut: store the icon in the title until pages have a separate icon field.
	const titleIcon = $derived(emojis.find((icon) => title.startsWith(icon + ' ')) ?? '');
	function chooseIcon(icon: string) {
		const name = titleIcon ? title.slice(titleIcon.length + 1) : title;
		title = icon ? icon + ' ' + name : name;
	}

	async function save() {
		if (!current) return;
		const patch = (version: number) =>
			ok(client.PATCH('/api/v2/workspaces/{ws}/pages/{id}', { params: { path: { ws: slug, id: current!.id } }, body: live ? { base_version: version, title } : { base_version: version, title, content } }));
		try {
			let version = current.version;
			// The live text moves the version on while others type, so the title is saved against the version as it is now.
			if (live) version = (await ok(client.GET('/api/v2/workspaces/{ws}/pages/{id}', { params: { path: { ws: slug, id: current.id } } }))).version;
			try {
				current = await patch(version);
			} catch (e) {
				if (!live || !(e instanceof ApiError) || e.status !== 409) throw e;
				current = await patch((await ok(client.GET('/api/v2/workspaces/{ws}/pages/{id}', { params: { path: { ws: slug, id: current.id } } }))).version);
			}
			title = current.title;
			if (!live) content = current.content;
			conflict = false;
			await loadList();
			toast.success(m.pg_saved());
		} catch (e) {
			if (e instanceof ApiError && e.status === 409) conflict = true;
			else toast.error(errorText(e, m.pg_error_save()));
		}
	}

	async function setLabels(next: string[]) {
		if (!current) return;
		try {
			await ok(client.PUT('/api/v2/workspaces/{ws}/pages/{id}/labels', { params: { path: { ws: slug, id: current.id } }, body: { labels: next } }));
			await loadList();
		} catch (e) {
			toast.error(errorText(e, m.pgl_error()));
		}
	}
	const currentLabels = $derived(pages.find((p) => p.id === current?.id)?.labels ?? []);
	async function addLabel(e: Event) {
		e.preventDefault();
		const l = labelDraft.trim();
		labelDraft = '';
		if (l && !currentLabels.some((x) => x.toLowerCase() === l.toLowerCase())) await setLabels([...currentLabels, l]);
	}

	async function history() {
		if (!current) return;
		showHistory = !showHistory;
		if (showHistory) versions = (await ok(client.GET('/api/v2/workspaces/{ws}/pages/{id}/versions', { params: { path: { ws: slug, id: current.id } } }))).items;
	}
	async function restore(v: PageVersion) {
		if (!current || !(await confirmDialog({ title: m.pg_confirm_restore({ version: v.version }), action: m.confirm_restore() }))) return;
		current = await ok(client.POST('/api/v2/workspaces/{ws}/pages/{id}/versions/{n}/restore', { params: { path: { ws: slug, id: current.id, n: v.version } } }));
		title = current.title;
		content = current.content;
		showHistory = false;
		restored++;
		await loadList();
	}
	async function archive() {
		if (!current || !(await confirmDialog({ title: m.pg_confirm_archive({ title: current.title }), action: m.confirm_archive() }))) return;
		await ok(client.DELETE('/api/v2/workspaces/{ws}/pages/{id}', { params: { path: { ws: slug, id: current.id } } }));
		current = null;
		await loadList();
		goto(page.url.pathname);
	}
	const when = (iso: string) => new Intl.DateTimeFormat(getLocale(), { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }).format(new Date(iso));
</script>

<div class="flex h-full min-w-0">
	<!-- On a phone the tree and the page take turns: the tree while none is chosen, the page once one is. -->
	<aside class="flex w-60 shrink-0 flex-col border-r max-md:w-full max-md:border-r-0 {selected ? 'max-md:hidden' : ''} {selected && treeCollapsed ? 'md:hidden' : ''}" aria-label={m.pg_pages()}>
		<div class="shrink-0 border-b">
			<div class="flex h-12 items-center justify-between gap-2 px-3">
				<h2 class="px-1 text-sm font-semibold">{project ? m.pg_pages() : m.pg_wiki()}</h2>
				{#if selected}<Button variant="ghost" size="icon-sm" class="hidden md:inline-flex" aria-label={m.pg_toggle_tree()} title={m.pg_toggle_tree()} aria-expanded={true} onclick={() => (treeCollapsed = true)}><PanelLeftIcon class="size-4" aria-hidden="true" /></Button>{/if}
			</div>
			<div class="space-y-2 px-3 pb-3">
				<Button size="sm" variant="outline" class="w-full justify-start" onclick={() => create(null)}><PlusIcon class="size-4" />{m.pg_new()}</Button>
				{#if !project}
					<Button size="sm" variant="ghost" class="w-full justify-start" aria-current={!selected && view === 'home' ? 'page' : undefined} onclick={() => { activeLabel = ''; goto(page.url.pathname); }}>
						<HomeIcon class="size-4" />{m.nav_home()}
					</Button>
					<Button size="sm" variant="ghost" class="w-full justify-start" aria-current={view === 'library' ? 'page' : undefined} onclick={() => { activeLabel = ''; goto(`${page.url.pathname}?view=library`); }}>
						<LibraryIcon class="size-4" />{m.wiki_library()}
					</Button>
				{/if}
			</div>
		</div>
		{#if !project && labelCounts.length}
			<details class="border-b px-3 py-2 text-sm">
				<summary class="cursor-pointer py-1 text-xs font-medium text-muted-foreground">{m.pgl_labels()}</summary>
				<ul class="max-h-36 overflow-y-auto">
					{#each labelCounts as [label] (label)}
						<li><Button variant="ghost" size="sm" class="w-full justify-start" aria-pressed={activeLabel === label} onclick={() => (activeLabel = activeLabel === label ? '' : label)}>{label}</Button></li>
					{/each}
				</ul>
			</details>
		{/if}
		<h3 class="px-4 pt-3 pb-1 text-xs font-medium text-muted-foreground">{m.pg_pages()}</h3>
		<ul class="min-h-0 flex-1 overflow-y-auto px-2 pb-3" data-testid="page-tree">
			{#each activeLabel ? labelled.map((p) => ({ p, depth: 0 })) : tree as { p, depth } (p.id)}
				<li>
					<div class="group flex items-center rounded-md hover:bg-accent {selected === p.id ? 'bg-accent font-medium' : ''}" style="padding-left:{depth * 14}px">
						<button class="flex min-w-0 flex-1 items-center gap-2 px-2 py-1.5 text-left text-sm" aria-current={selected === p.id ? 'page' : undefined} onclick={() => open(p.id)}>
							{#if depth}<ChevronRightIcon class="size-3 shrink-0 text-muted-foreground" />{/if}<FileIcon class="size-4 shrink-0 text-muted-foreground" />
							<span class="truncate">{p.title}</span>
						</button>
						<button class="mr-1 hidden rounded p-1 text-muted-foreground hover:bg-background group-hover:block" aria-label={m.pg_new_sub({ title: p.title })} onclick={() => create(p.id)}><PlusIcon class="size-3.5" /></button>
					</div>
				</li>
			{:else}
				{#if loading}
					{#each [0, 1, 2, 3] as n (n)}<li class="px-3 py-2" aria-hidden="true"><Skeleton class={n % 2 ? 'h-4 w-3/5' : 'h-4 w-4/5'} /></li>{/each}
				{:else}
					<li class="px-3 py-6 text-center text-sm text-muted-foreground">
						{error || m.pg_none()}
						{#if !error}<button type="button" class="mt-2 block w-full rounded-md border px-3 py-1.5 text-xs text-foreground hover:bg-accent" onclick={() => create(null)}>{m.pg_first()}</button>{/if}
					</li>
				{/if}
			{/each}
		</ul>
	</aside>

	<section class="flex min-w-0 flex-1 flex-col {page.url.searchParams.get('page') ? '' : 'max-md:hidden'} {wide ? '[&_.max-w-3xl]:max-w-none' : ''}" data-wide={wide}>
		{#if current}
			<div class="flex min-h-12 shrink-0 flex-wrap items-center gap-x-2 gap-y-1 border-b px-3 py-1 text-sm md:px-4" data-testid="page-actions" data-fold-room>
				{#if treeCollapsed}<Button variant="ghost" size="icon-sm" class="hidden md:inline-flex" aria-label={m.pg_toggle_tree()} title={m.pg_toggle_tree()} aria-expanded={false} onclick={() => (treeCollapsed = false)}><PanelLeftIcon class="size-4" aria-hidden="true" /></Button>{/if}
				<button type="button" class="-ml-2 rounded-md px-2 py-1 text-xs text-muted-foreground hover:bg-foreground/5 md:hidden" onclick={() => goto(page.url.pathname)}><ChevronLeftIcon class="mr-0.5 inline size-3" aria-hidden="true" />{project ? m.pg_pages() : m.pg_wiki()}</button>
				<div class="flex min-w-0 items-center gap-2 text-sm" title={m.pg_version({ version: current.version })}>
					<span class="hidden shrink-0 text-muted-foreground md:inline">{project ? m.pg_pages() : m.pg_wiki()}</span>
					<ChevronRightIcon class="hidden size-3 shrink-0 text-muted-foreground md:block" aria-hidden="true" />
					<FileIcon class="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
					<span class="max-w-28 truncate sm:max-w-52">{title || m.pg_untitled()}</span>
				</div>
				<ul class="flex min-w-0 flex-wrap items-center gap-1 max-md:order-last max-md:basis-full" data-testid="page-labels" aria-label={m.pgl_labels()}>
					{#each currentLabels as l (l)}
						<li class="flex items-center gap-1 rounded-full border py-0.5 pl-2 pr-1 text-xs">{l}<button class="grid size-4 place-items-center rounded-full hover:bg-foreground/[.08]" aria-label={m.pgl_remove({ label: l })} onclick={() => setLabels(currentLabels.filter((x) => x !== l))}><XIcon class="size-3.5" aria-hidden="true" /></button></li>
					{/each}
					<li><form onsubmit={addLabel}><input class="h-6 w-28 rounded-md border bg-transparent px-2 text-xs" aria-label={m.pgl_add()} placeholder={m.pgl_add_placeholder()} bind:value={labelDraft} maxlength="30" /></form></li>
				</ul>
				<div class="ml-auto flex min-w-0 flex-wrap items-center justify-end gap-1 md:gap-2">
					{#if sharing?.locked}<span class="rounded-full border px-2 py-0.5 text-xs text-muted-foreground" data-testid="page-locked">{m.share_locked_badge()}</span>{/if}
					{#if sharing?.restricted}<span class="rounded-full border px-2 py-0.5 text-xs text-muted-foreground" data-testid="page-restricted">{m.share_restricted_badge()}</span>{/if}
					<Button size="sm" variant="outline" data-testid="page-share" onclick={() => (shareOpen = true)}>{m.share_button()}</Button>
					<button type="button" class="grid size-8 place-items-center rounded-md hover:bg-foreground/5" aria-label={m.pm_copy_link()} title={m.pm_copy_link()} onclick={copyLink}><LinkIcon class="size-4" /></button>
					<button type="button" class="grid size-8 place-items-center rounded-md hover:bg-foreground/5" aria-label={favorites.items.length >= 0 && isFavorite('page', current.id) ? m.pm_unstar() : m.pm_star()} aria-pressed={isFavorite('page', current.id)} data-testid="page-star" onclick={() => current && toggleFavorite(slug, 'page', current.id)}><StarIcon class="size-4 {isFavorite('page', current.id) ? 'fill-amber-400 text-amber-500' : ''}" /></button>
					<DropdownMenu.Root>
						<DropdownMenu.Trigger class="grid size-8 place-items-center rounded-md hover:bg-foreground/5" aria-label={m.pm_more()} data-testid="page-menu"><EllipsisIcon class="size-4" /></DropdownMenu.Trigger>
						<DropdownMenu.Content align="end" class="w-52">
							<DropdownMenu.CheckboxItem checked={wide} onCheckedChange={(v) => setWide(!!v)}>{m.pm_wide()}</DropdownMenu.CheckboxItem>
							<DropdownMenu.Item onclick={copyMarkdown}>{m.pm_copy_md()}</DropdownMenu.Item>
							<DropdownMenu.Item onclick={duplicate}>{m.pm_duplicate()}</DropdownMenu.Item>
							<DropdownMenu.Item onclick={exportMarkdown}>{m.pm_export()}</DropdownMenu.Item>
							<DropdownMenu.Separator />
							<DropdownMenu.Item onclick={history}>{m.pg_history()}</DropdownMenu.Item>
							<DropdownMenu.Item onclick={archive} class="text-red-700 dark:text-red-400">{m.pg_archive()}</DropdownMenu.Item>
						</DropdownMenu.Content>
					</DropdownMenu.Root>
					<!-- Save appears only while there is a title change to save: the text itself is saved live. -->
					{#if dirty}<Button size="sm" onclick={save}>{m.pg_save()}</Button>{/if}
				</div>
			</div>
			{#if conflict}
				<div class="flex items-center gap-3 border-b bg-amber-50 px-4 py-2 text-sm text-amber-900" role="alert">
					{m.pg_conflict()}
					<Button size="sm" variant="outline" onclick={() => current && loadPage(current.id)}>{m.pg_discard()}</Button>
				</div>
			{/if}
			<div class="flex min-h-0 flex-1 flex-col md:flex-row">
				<div class="min-w-0 flex-1 overflow-y-auto">
					{#snippet heading()}
						<div class="mb-4 space-y-2">
							<div class="flex flex-wrap items-center gap-1">
								<DropdownMenu.Root>
									<DropdownMenu.Trigger class="flex h-7 items-center gap-1.5 rounded-md px-2 text-xs text-muted-foreground hover:bg-accent">
										{#if titleIcon}<span aria-hidden="true">{titleIcon}</span>{:else}<SmileIcon class="size-4" aria-hidden="true" />{/if}{m.pj_emoji()}
									</DropdownMenu.Trigger>
									<DropdownMenu.Content align="start" class="max-h-64 w-44 overflow-y-auto">
										{#if titleIcon}<DropdownMenu.Item onSelect={() => chooseIcon('')}>{m.pg_remove_icon()}</DropdownMenu.Item>{/if}
										{#each emojis as icon (icon)}<DropdownMenu.Item onSelect={() => chooseIcon(icon)}>{icon}</DropdownMenu.Item>{/each}
									</DropdownMenu.Content>
								</DropdownMenu.Root>
								<DropdownMenu.Root onOpenChange={(open) => { if (open) loadTemplates(); }}>
									<DropdownMenu.Trigger class="flex h-7 items-center gap-1.5 rounded-md px-2 text-xs text-muted-foreground hover:bg-accent">
										<LayersIcon class="size-4" aria-hidden="true" />{m.pg_insert_template()}
									</DropdownMenu.Trigger>
									<DropdownMenu.Content align="start" class="max-h-64 w-52 overflow-y-auto">
										{#each pageTemplates as template (template.id)}
											<DropdownMenu.Item onSelect={() => insertTemplate(template)}>{template.name}</DropdownMenu.Item>
										{:else}
											<DropdownMenu.Item disabled>{m.tp_none()}</DropdownMenu.Item>
										{/each}
									</DropdownMenu.Content>
								</DropdownMenu.Root>
								<button type="button" class="flex h-7 items-center gap-1.5 rounded-md px-2 text-xs text-muted-foreground hover:bg-accent" aria-pressed={aiOpen} onclick={() => (aiOpen = !aiOpen)} data-testid="page-ai"><SparklesIcon class="size-4" aria-hidden="true" />{m.ai_compose_button()}</button>
							</div>
							{#if aiOpen}<AiCompose {slug} page={current?.id} oncancel={() => (aiOpen = false)} onwrite={aiInsert} />{/if}
							<input class="block w-full bg-transparent text-3xl font-semibold tracking-tight outline-none focus-visible:underline" aria-label={m.pg_title_label()} placeholder={m.pg_untitled()} bind:value={title} />
						</div>
					{/snippet}
					<div class={live ? 'w-full' : 'mx-auto max-w-3xl px-4 py-7 sm:px-8 md:py-12'} data-testid="page-canvas">
						{#if live}
							{#key current.id + ':' + restored}
								<CollabEditor bind:this={collab} {slug} page={current.id} {heading} onunavailable={() => (live = false)} />
							{/key}
						{:else}
							{@render heading()}
							<div class="mt-4 flex max-w-3xl justify-end">
								<Button variant="ghost" size="sm" aria-pressed={plainPreview} onclick={() => (plainPreview = !plainPreview)}>{plainPreview ? m.tb_edit() : m.tb_preview()}</Button>
							</div>
							{#if plainSummary}<div class="mt-4"><SummaryCard {slug} page={current.id} onclose={() => (plainSummary = false)} /></div>{/if}
							{#if plainPreview}<MarkdownView text={content} class="mt-4 min-h-[60vh] max-w-3xl" />{/if}
							{#key current.id + ':' + restored}
								<div class={plainPreview ? 'hidden' : 'mt-4 max-w-3xl'}>
									<DocumentEditor bind:this={plain} toolbar class="min-h-[60vh]" label={m.pg_text_label()} placeholder={m.pg_text_placeholder()} value={content} oninput={(next) => (content = next)} onfiles={plainAttach} files={plainStore?.loaded ? plainStore.items : undefined} onsummary={() => (plainSummary = !plainSummary)} />
								</div>
							{/key}
						{/if}
					</div>
					{#key current.id}
						<div class="mx-auto max-w-3xl px-4 pb-10 sm:px-8"><FilesPanel target={{ kind: 'page', ws: slug, id: current.id }} canEdit testid="page-files" /></div>
						<div class="mx-auto max-w-3xl px-4 pb-8 sm:px-8"><PageBacklinks {slug} page={current.id} /></div>
					{/key}
				</div>
				{#if showHistory}
					<aside class="max-h-[40vh] shrink-0 overflow-y-auto border-t p-3 md:max-h-none md:w-64 md:border-l md:border-t-0" aria-label={m.pg_version_history()}>
						<h3 class="mb-2 text-xs font-medium text-muted-foreground">{m.pg_history()}</h3>
						<ul class="space-y-1">
							{#each versions as v (v.version)}
								<li class="flex items-center justify-between rounded-md px-2 py-1.5 text-sm hover:bg-accent">
									<span>v{v.version} <span class="text-xs text-muted-foreground">{when(v.created_at)}</span></span>
									{#if v.version !== current.version}<button class="text-xs underline" onclick={() => restore(v)}>{m.pg_restore()}</button>{:else}<span class="text-xs text-muted-foreground">{m.pg_current()}</span>{/if}
								</li>
							{/each}
						</ul>
					</aside>
				{/if}
			</div>
		{:else}
			<div class="flex-1 overflow-y-auto" data-testid="wiki-home">
				{#if view === 'library'}
					<div class="mx-auto max-w-5xl space-y-4 px-8 py-8" data-testid="wiki-library">
						<h1 class="text-2xl font-semibold">{m.wiki_library()}</h1>
						<div class="flex flex-wrap items-center gap-2 border-b">
							<div class="flex gap-1" role="tablist">
								{#each [['all', m.wiki_tab_all()], ['recent', m.pgl_recent()], ['favorites', m.wiki_tab_favorites()]] as [id, label] (id)}
									<button role="tab" aria-selected={libTab === id} class="-mb-px border-b-2 px-3 py-2 text-sm {libTab === id ? 'border-foreground font-medium' : 'border-transparent text-muted-foreground hover:text-foreground'}" onclick={() => (libTab = id as typeof libTab)}>{label}</button>
							{/each}
							</div>
							<label class="relative ml-auto mb-1"><SearchIcon class="pointer-events-none absolute left-2 top-2 size-4 text-muted-foreground" aria-hidden="true" /><input class="h-8 w-52 rounded-md border bg-transparent pl-8 pr-2 text-sm" placeholder={m.wiki_search()} aria-label={m.wiki_search()} bind:value={libQuery} /></label>
						</div>
						<div class="overflow-x-auto rounded-lg border">
							<table class="w-full text-sm">
								<thead class="border-b bg-muted/40 text-left text-xs text-muted-foreground"><tr>
									<th class="px-3 py-2 font-medium"><button class="hover:text-foreground" onclick={() => (libSort = 'title')}>{m.wiki_col_page()}</button></th>
									<th class="px-3 py-2 font-medium">{m.wiki_col_labels()}</th>
									<th class="px-3 py-2 font-medium"><button class="hover:text-foreground" onclick={() => (libSort = 'updated')}>{m.wiki_col_updated()}</button></th>
								</tr></thead>
								<tbody>
									{#each libRows as p (p.id)}
										<tr class="h-11 cursor-pointer border-b last:border-0 hover:bg-accent/50" onclick={() => open(p.id)}>
											<td class="px-3"><button class="flex items-center gap-2 text-left" onclick={(e) => { e.stopPropagation(); open(p.id); }}><FileIcon class="size-4 shrink-0 text-muted-foreground" aria-hidden="true" /><span class="truncate">{p.title || m.pg_untitled()}</span>{#if isFavorite('page', p.id)}<StarIcon class="size-3.5 fill-amber-400 text-amber-500" aria-hidden="true" />{/if}</button></td>
											<td class="px-3"><span class="flex flex-wrap gap-1">{#each p.labels as l (l)}<span class="rounded-full border px-2 py-0.5 text-xs">{l}</span>{/each}</span></td>
											<td class="px-3 text-muted-foreground">{when(p.updated_at)}</td>
										</tr>
									{:else}
										<tr><td colspan="3" class="px-3 py-8 text-center text-muted-foreground">{libTab === 'favorites' && !libQuery ? m.wiki_no_favorites() : m.wiki_no_matches()}</td></tr>
									{/each}
								</tbody>
							</table>
						</div>
					</div>
				{:else if loading}
					<div class="mx-auto max-w-2xl space-y-3 px-8 py-10" role="status" aria-label={m.common_loading()}><Skeleton class="h-4 w-2/3" /><Skeleton class="h-4 w-full" /><Skeleton class="h-4 w-5/6" /></div>
				{:else}
					<div class="mx-auto max-w-2xl space-y-8 px-8 py-10">
						<p class="text-sm text-muted-foreground">{m.pg_select()}</p>
						<section class="space-y-2">
							<h2 class="text-sm font-medium">{m.pgl_labels()}</h2>
							{#if labelCounts.length === 0}
								<p class="text-sm text-muted-foreground">{m.pgl_no_labels()}</p>
							{:else}
								<ul class="flex flex-wrap gap-2">
									{#each labelCounts as [l, n] (l)}
										<li><button class="rounded-full border px-3 py-1 text-sm hover:bg-accent {activeLabel === l ? 'bg-accent font-medium' : ''}" aria-pressed={activeLabel === l} title={m.pgl_filter({ label: l })} onclick={() => (activeLabel = activeLabel === l ? '' : l)}>{l} <span class="text-muted-foreground" aria-hidden="true">{n}</span></button></li>
									{/each}
								</ul>
							{/if}
						</section>
						{#if activeLabel}
							<section class="space-y-2">
								<h2 class="flex items-center gap-3 text-sm font-medium">{m.pgl_matches({ label: activeLabel })} <button class="text-xs font-normal text-muted-foreground underline" onclick={() => (activeLabel = '')}>{m.pgl_clear()}</button></h2>
								<ul class="divide-y rounded-lg border" data-testid="label-matches">
									{#each labelled as p (p.id)}<li><button class="flex w-full items-center gap-2 px-3 py-2 text-left text-sm hover:bg-accent" onclick={() => open(p.id)}><FileIcon class="size-4 text-muted-foreground" />{p.title}</button></li>{:else}<li class="px-3 py-3 text-sm text-muted-foreground">{m.pgl_none_match()}</li>{/each}
								</ul>
							</section>
						{/if}
						{#if recent.length > 0}
							<section class="space-y-2">
								<h2 class="text-sm font-medium">{m.pgl_recent()}</h2>
								<ul class="divide-y rounded-lg border" data-testid="recent-pages">
									{#each recent as p (p.id)}<li><button class="flex w-full items-center gap-2 px-3 py-2 text-left text-sm hover:bg-accent" onclick={() => open(p.id)}><FileIcon class="size-4 text-muted-foreground" /><span class="truncate">{p.title}</span><span class="ml-auto text-xs text-muted-foreground">{when(p.updated_at)}</span></button></li>{/each}
								</ul>
							</section>
						{/if}
					</div>
				{/if}
			</div>
		{/if}
	</section>
</div>

{#if current}<ShareDialog {slug} page={current.id} bind:open={shareOpen} onchange={(x) => (sharing = x)} />{/if}

<Dialog.Root bind:open={dialogOpen}>
	<Dialog.Content class="max-w-md">
		<Dialog.Title>{parentOfNew ? m.pg_prompt_sub() : m.pg_prompt_new()}</Dialog.Title>
		<Dialog.Description class="sr-only">{m.pg_new()}</Dialog.Description>
		<form class="space-y-3" onsubmit={pageForm.submit} novalidate>
			<div>
				<Input {...pageForm.field('title')} aria-label={parentOfNew ? m.pg_prompt_sub() : m.pg_prompt_new()} bind:value={newTitle} />
				<FieldError name="title" error={pageForm.errors.title} />
			</div>
			{#if pageTemplates.length}
				<select class="h-9 w-full rounded-md border bg-background px-3 text-sm" aria-label={m.tp_use()} bind:value={pageTemplateId} onchange={() => { const t = pageTemplates.find((x) => x.id === pageTemplateId); const title = (t?.data as { title?: string } | undefined)?.title; if (title && !newTitle.trim()) newTitle = title; }}>
					<option value="">{m.tp_use_none()}</option>
					{#each pageTemplates as t (t.id)}<option value={t.id}>{t.name}</option>{/each}
				</select>
			{/if}
			{#if pageForm.formError && !pageForm.errors.title}<p class="text-sm text-destructive" role="alert">{pageForm.formError}</p>{/if}
			<div class="flex justify-end"><Button type="submit" aria-busy={pageForm.busy} disabled={pageForm.busy}>{m.common_create()}</Button></div>
		</form>
	</Dialog.Content>
</Dialog.Root>
