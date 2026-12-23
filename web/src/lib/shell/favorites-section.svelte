<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { m } from '#lib/paraglide/messages.js';
	import { workspace } from '#lib/workspace.svelte';
	import { favorites, toggleFavorite, createFolder, renameFolder, deleteFolder, saveLayout, currentLayout, type Favorite } from '#lib/favorites.svelte';
	import { arrangeFavorites, moveThing, moveFolder, keyOf } from '#lib/favorites-model';
	import { confirmDialog } from '#lib/confirm.svelte';
	import { errorText } from '#lib/errors';
	import ProjectMenu from '#lib/projects/project-menu.svelte';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu';
	import ChevronDownIcon from '@lucide/svelte/icons/chevron-down';
	import ChevronRightIcon from '@lucide/svelte/icons/chevron-right';
	import FolderIcon from '@lucide/svelte/icons/folder';
	import FolderPlusIcon from '@lucide/svelte/icons/folder-plus';
	import GripIcon from '@lucide/svelte/icons/grip-vertical';
	import EllipsisIcon from '@lucide/svelte/icons/ellipsis';
	import StarIcon from '@lucide/svelte/icons/star';
	import LinkIcon from '@lucide/svelte/icons/link-2';
	import PencilIcon from '@lucide/svelte/icons/pencil';
	import TrashIcon from '@lucide/svelte/icons/trash-2';

	let { slug, expanded = $bindable(true) }: { slug: string; expanded: boolean } = $props();
	const base = $derived(`/app/${slug}`);

	const view = $derived(arrangeFavorites(favorites.items, favorites.folders));
	const href = (f: Favorite) =>
		f.kind === 'work_item' ? `${base}/projects/${f.project}/work-items?peek=${f.sequence}` : f.kind === 'page' ? (f.project ? `${base}/projects/${f.project}/pages?page=${f.id}` : `${base}/wiki?page=${f.id}`) : `${base}/projects/${f.project}/overview`;
	const titleOf = (f: Favorite) => (f.kind === 'work_item' ? `${f.label} ${f.title}` : f.title);
	const projectOf = (f: Favorite) => (f.kind === 'project' ? workspace.projects.find((p) => p.id === f.id) : undefined);

	// Folders open and closed, kept in this browser.
	const CLOSED_KEY = 'alur.sidebar.folders';
	let closed = $state<Record<string, boolean>>((() => {
		try {
			return JSON.parse(localStorage.getItem(CLOSED_KEY) ?? '{}');
		} catch {
			return {};
		}
	})());
	function toggleFolder(id: string) {
		closed[id] = !closed[id];
		try {
			localStorage.setItem(CLOSED_KEY, JSON.stringify($state.snapshot(closed)));
		} catch {
			/* it just will not be remembered */
		}
	}

	// A folder being named: a new one (id '') or an existing one.
	let naming = $state<{ id: string; name: string } | null>(null);
	let busy = false;
	async function commitName() {
		const n = naming;
		if (!n || busy) return;
		naming = null;
		const name = n.name.trim();
		if (!name) return;
		busy = true;
		const done = n.id ? await renameFolder(slug, n.id, name) : await createFolder(slug, name);
		busy = false;
		if (!done) toast.error(errorText(null, m.fav_folder_error()));
	}
	function focusOnMount(el: HTMLInputElement) {
		el.focus();
		el.select();
	}
	function startNew() {
		expanded = true;
		naming = { id: '', name: '' };
	}
	async function removeFolder(id: string, name: string) {
		if (!(await confirmDialog({ title: m.fav_confirm_delete_folder({ name }), action: m.confirm_delete() }))) return;
		if (!(await deleteFolder(slug, id))) toast.error(errorText(null, m.fav_folder_error()));
	}
	async function copyLink(f: Favorite) {
		try {
			await navigator.clipboard.writeText(`${location.origin}${href(f)}`);
			toast.success(m.pm2_link_copied());
		} catch {
			toast.error(m.pm2_error());
		}
	}

	// Dragging: a thing or a folder is lifted, and what it is over says where it would land.
	let drag = $state<{ type: 'thing'; kind: string; id: string } | { type: 'folder'; id: string } | null>(null);
	let over = $state<string>(''); // 'thing:<key>' | 'folder:<id>' | 'end'
	function lift(e: DragEvent, d: NonNullable<typeof drag>) {
		drag = d;
		e.dataTransfer?.setData('text/plain', d.id); // Firefox starts no drag without data
		if (e.dataTransfer) e.dataTransfer.effectAllowed = 'move';
	}
	function drop(e: DragEvent, target: { thing: Favorite } | { folder: string } | 'end') {
		e.preventDefault();
		e.stopPropagation();
		const d = drag;
		drag = null;
		over = '';
		if (!d) return;
		let next = currentLayout();
		if (d.type === 'thing') {
			next = moveThing(next, d, target === 'end' ? { into: null } : 'thing' in target ? { before: target.thing } : { into: target.folder });
		} else {
			next = moveFolder(next, d.id, target === 'end' ? null : 'folder' in target ? target.folder : null);
		}
		saveLayout(slug, next).then((ok) => !ok && toast.error(m.fav_reorder_error()));
	}
	function allow(e: DragEvent, id: string) {
		if (!drag) return;
		e.preventDefault();
		if (e.dataTransfer) e.dataTransfer.dropEffect = 'move';
		over = id;
	}
	const mark = (id: string) => (drag && over === id ? 'before:pointer-events-none before:absolute before:inset-x-1 before:-top-px before:z-20 before:h-0.5 before:rounded-full before:bg-primary' : '');
</script>

{#snippet itemRow(f: Favorite, nested: boolean)}
	{@const project = projectOf(f)}
	<li
		class="group/row relative {mark('thing:' + keyOf(f))} {drag && drag.type === 'thing' && keyOf(drag) === keyOf(f) ? 'opacity-40' : ''}"
		draggable="true"
		ondragstart={(e) => lift(e, { type: 'thing', kind: f.kind, id: f.id })}
		ondragend={() => ((drag = null), (over = ''))}
		ondragover={(e) => allow(e, 'thing:' + keyOf(f))}
		ondrop={(e) => drop(e, { thing: f })}
		data-testid="favorite-row"
	>
		<span class="pointer-events-none absolute -left-1 top-1/2 -translate-y-1/2 text-muted-foreground opacity-0 group-hover/row:opacity-100" aria-hidden="true" title={m.fav_drag()}><GripIcon class="size-3.5" /></span>
		<a href={href(f)} class="flex items-center gap-2 rounded-md py-1.5 pr-8 text-sm hover:bg-foreground/[.04] {nested ? 'pl-7' : 'pl-2'}" draggable="false">
			{#if project}
				<span class="grid size-5 shrink-0 place-items-center rounded bg-muted text-[10px] font-semibold">{project.icon || project.identifier.slice(0, 1)}</span>
			{:else}
				<StarIcon class="size-3.5 shrink-0 fill-current text-amber-500" />
			{/if}
			<span class="truncate">{titleOf(f)}</span>
		</a>
		<span class="absolute right-1 top-1/2 -translate-y-1/2 opacity-0 focus-within:opacity-100 group-hover/row:opacity-100 max-md:opacity-100 has-[[data-state=open]]:opacity-100">
			{#if project}
				<ProjectMenu {slug} {project} align="start" class="grid size-6 place-items-center rounded text-muted-foreground hover:bg-foreground/[.08]" />
			{:else}
				<DropdownMenu.Root>
					<DropdownMenu.Trigger class="grid size-6 place-items-center rounded text-muted-foreground hover:bg-foreground/[.08]" aria-label={m.fav_options({ name: titleOf(f) })}><EllipsisIcon class="size-4" /></DropdownMenu.Trigger>
					<DropdownMenu.Content align="start" class="w-52">
						<DropdownMenu.Item onclick={() => (location.href = href(f))}><StarIcon class="size-4" /> {m.fav_open()}</DropdownMenu.Item>
						<DropdownMenu.Item onclick={() => copyLink(f)}><LinkIcon class="size-4" /> {m.fav_copy_link()}</DropdownMenu.Item>
						<DropdownMenu.Item onclick={() => toggleFavorite(slug, f.kind as 'work_item' | 'page' | 'project', f.id)}><StarIcon class="size-4" /> {m.fav_remove()}</DropdownMenu.Item>
					</DropdownMenu.Content>
				</DropdownMenu.Root>
			{/if}
		</span>
	</li>
{/snippet}

{#if favorites.items.length > 0 || favorites.folders.length > 0 || naming}
	<section aria-label={m.nav_favorites()} data-testid="favorites">
		<div class="flex items-center justify-between pr-1 text-xs font-medium text-muted-foreground">
			<button class="flex flex-1 items-center px-2 py-1 text-left" aria-expanded={expanded} onclick={() => (expanded = !expanded)}>{m.nav_favorites()}</button>
			<button class="grid size-5 place-items-center rounded hover:bg-foreground/[.06]" aria-label={m.fav_new_folder()} title={m.fav_new_folder()} onclick={startNew} data-testid="new-folder"><FolderPlusIcon class="size-3.5" /></button>
			<button class="grid size-5 place-items-center rounded hover:bg-foreground/[.06]" aria-label={m.nav_favorites()} onclick={() => (expanded = !expanded)}>
				{#if expanded}<ChevronDownIcon class="size-3.5" />{:else}<ChevronRightIcon class="size-3.5" />{/if}
			</button>
		</div>
		{#if expanded}
			<ul class="space-y-0.5" ondragover={(e) => allow(e, 'end')} ondrop={(e) => drop(e, 'end')} role="list">
				{#if naming && naming.id === ''}
					<li class="flex items-center gap-2 px-2 py-1">
						<FolderIcon class="size-4 shrink-0 text-muted-foreground" />
						<input class="h-7 min-w-0 flex-1 rounded-md border border-primary bg-background px-2 text-sm outline-none" placeholder={m.fav_folder_placeholder()} maxlength="60" bind:value={naming.name} use:focusOnMount onkeydown={(e) => (e.key === 'Enter' ? commitName() : e.key === 'Escape' && (naming = null))} onblur={commitName} data-testid="folder-name" />
					</li>
				{/if}
				{#each view.folders as folder (folder.id)}
					<li class="{mark('folder:' + folder.id)} {drag && drag.type === 'folder' && drag.id === folder.id ? 'opacity-40' : ''}" data-testid="favorite-folder">
						<div
							class="group/row relative"
							data-testid="folder-row"
							role="group"
							draggable="true"
							ondragstart={(e) => lift(e, { type: 'folder', id: folder.id })}
							ondragend={() => ((drag = null), (over = ''))}
							ondragover={(e) => allow(e, 'folder:' + folder.id)}
							ondrop={(e) => drop(e, { folder: folder.id })}
						>
							<span class="pointer-events-none absolute -left-1 top-1/2 -translate-y-1/2 text-muted-foreground opacity-0 group-hover/row:opacity-100" aria-hidden="true" title={m.fav_drag()}><GripIcon class="size-3.5" /></span>
							{#if naming && naming.id === folder.id}
								<div class="flex items-center gap-2 px-2 py-1">
									<FolderIcon class="size-4 shrink-0 text-muted-foreground" />
									<input class="h-7 min-w-0 flex-1 rounded-md border border-primary bg-background px-2 text-sm outline-none" maxlength="60" bind:value={naming.name} use:focusOnMount onkeydown={(e) => (e.key === 'Enter' ? commitName() : e.key === 'Escape' && (naming = null))} onblur={commitName} />
								</div>
							{:else}
								<button class="flex w-full items-center gap-2 rounded-md py-1.5 pl-2 pr-8 text-left text-sm hover:bg-foreground/[.04]" aria-expanded={!closed[folder.id]} onclick={() => toggleFolder(folder.id)}>
									<FolderIcon class="size-4 shrink-0 text-muted-foreground" />
									<span class="truncate">{folder.name}</span>
									<span class="ml-auto text-muted-foreground">{#if closed[folder.id]}<ChevronRightIcon class="size-3.5" />{:else}<ChevronDownIcon class="size-3.5" />{/if}</span>
								</button>
								<span class="absolute right-1 top-1/2 -translate-y-1/2 opacity-0 focus-within:opacity-100 group-hover/row:opacity-100 max-md:opacity-100 has-[[data-state=open]]:opacity-100">
									<DropdownMenu.Root>
										<DropdownMenu.Trigger class="grid size-6 place-items-center rounded text-muted-foreground hover:bg-foreground/[.08]" aria-label={m.fav_options({ name: folder.name })}><EllipsisIcon class="size-4" /></DropdownMenu.Trigger>
										<DropdownMenu.Content align="start" class="w-48">
											<DropdownMenu.Item onclick={() => (naming = { id: folder.id, name: folder.name })}><PencilIcon class="size-4" /> {m.fav_rename_folder()}</DropdownMenu.Item>
											<DropdownMenu.Item class="text-destructive" onclick={() => removeFolder(folder.id, folder.name)}><TrashIcon class="size-4" /> {m.fav_delete_folder()}</DropdownMenu.Item>
										</DropdownMenu.Content>
									</DropdownMenu.Root>
								</span>
							{/if}
						</div>
						{#if !closed[folder.id]}
							<ul class="space-y-0.5">
								{#each folder.items as f (keyOf(f))}{@render itemRow(f, true)}{/each}
							</ul>
						{/if}
					</li>
				{/each}
				{#each view.loose as f (keyOf(f))}{@render itemRow(f, false)}{/each}
			</ul>
		{/if}
	</section>
{/if}
