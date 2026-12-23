<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { workspace } from '#lib/workspace.svelte';
	import ChevronDownIcon from '@lucide/svelte/icons/chevron-down';
	import ChevronRightIcon from '@lucide/svelte/icons/chevron-right';
	import HomeIcon from '@lucide/svelte/icons/house';
	import UserIcon from '@lucide/svelte/icons/user-round';
	import PencilIcon from '@lucide/svelte/icons/pencil-line';
	import StickyNoteIcon from '@lucide/svelte/icons/sticky-note';
	import FolderIcon from '@lucide/svelte/icons/folder-kanban';
	import ListIcon from '@lucide/svelte/icons/list-checks';
	import LayersIcon from '@lucide/svelte/icons/layers';
	import FileIcon from '@lucide/svelte/icons/file-text';
	import InboxIcon from '@lucide/svelte/icons/inbox';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import SettingsIcon from '@lucide/svelte/icons/settings';
	import HeartIcon from '@lucide/svelte/icons/heart';
	import UsersIcon from '@lucide/svelte/icons/users';
	import RepeatIcon from '@lucide/svelte/icons/refresh-cw';
	import BoxIcon from '@lucide/svelte/icons/box';
	import FlagIcon from '@lucide/svelte/icons/flag';
	import ActivityIcon from '@lucide/svelte/icons/activity';
	import { Button } from '#lib/components/ui/button';
	import { prefs } from '#lib/preferences.svelte';
	import { favorites } from '#lib/favorites.svelte';
	import { arrange, type NavKey } from '#lib/nav-model';
	import SlidersIcon from '@lucide/svelte/icons/sliders-horizontal';
	import PanelLeftIcon from '@lucide/svelte/icons/panel-left';
	import TargetIcon from '@lucide/svelte/icons/target';
	import UsersRoundIcon from '@lucide/svelte/icons/users-round';
	import ChartIcon from '@lucide/svelte/icons/chart-column';
	import LayoutDashboardIcon from '@lucide/svelte/icons/layout-dashboard';
	import HandshakeIcon from '@lucide/svelte/icons/handshake';
	import SparklesIcon from '@lucide/svelte/icons/sparkles';
	import EllipsisIcon from '@lucide/svelte/icons/ellipsis';
	import { goto } from '$app/navigation';
	import ProjectMenu from '#lib/projects/project-menu.svelte';
	import FavoritesSection from '#lib/shell/favorites-section.svelte';
	import { orderBy, moveId } from '#lib/favorites-model';
	import { saveProjectOrder } from '#lib/workspace.svelte';
	import { toast } from 'svelte-sonner';
	import GripIcon from '@lucide/svelte/icons/grip-vertical';

	let { slug, onnew, oncustomize, ontoggle }: { slug: string; onnew: () => void; oncustomize: () => void; ontoggle: () => void } = $props();

	// Open/closed state of the collapsible sections, kept in this browser so it survives reloads.
	const OPEN_KEY = 'alur.sidebar.sections';
	const openDefaults: Record<string, boolean> = { workspace: true, favorites: true, projects: true, more: false };
	function loadOpen(): Record<string, boolean> {
		try {
			const saved = JSON.parse(localStorage.getItem(OPEN_KEY) ?? '{}');
			const out = { ...openDefaults };
			for (const k of Object.keys(out)) if (typeof saved?.[k] === 'boolean') out[k] = saved[k];
			return out;
		} catch {
			return { ...openDefaults };
		}
	}
	let open = $state<Record<string, boolean>>(loadOpen());
	$effect(() => {
		try {
			localStorage.setItem(OPEN_KEY, JSON.stringify($state.snapshot(open)));
		} catch {
			// Storage unavailable (private mode / quota): the state just won't persist.
		}
	});

	const base = $derived(`/app/${slug}`);
	// Every item the sidebar can show, by the key a person's arrangement uses.
	const items = $derived<Record<NavKey, { label: string; href: string; icon: typeof HomeIcon; exact?: boolean; tour?: string }>>({
		home: { label: m.nav_home(), href: base, icon: HomeIcon, exact: true },
		inbox: { label: m.nav_inbox(), href: `${base}/inbox`, icon: InboxIcon },
		drafts: { label: m.nav_drafts(), href: `${base}/drafts`, icon: PencilIcon },
		'my-work': { label: m.nav_your_work(), href: `${base}/my-work`, icon: UserIcon },
		stickies: { label: m.nav_stickies(), href: `${base}/stickies`, icon: StickyNoteIcon },
		ask: { label: m.nav_ask(), href: `${base}/ask`, icon: SparklesIcon },
		projects: { label: m.nav_projects(), href: `${base}/projects`, icon: FolderIcon, exact: true, tour: 'projects' },
		views: { label: m.nav_views(), href: `${base}/views`, icon: LayersIcon },
		analytics: { label: m.nav_analytics(), href: `${base}/analytics`, icon: ChartIcon },
		dashboards: { label: m.nav_dashboards(), href: `${base}/dashboards`, icon: LayoutDashboardIcon },
		cycles: { label: m.nav_active_cycles(), href: `${base}/cycles`, icon: RepeatIcon },
		initiatives: { label: m.nav_initiatives(), href: `${base}/initiatives`, icon: TargetIcon },
		teamspaces: { label: m.nav_teamspaces(), href: `${base}/teamspaces`, icon: UsersRoundIcon },
		customers: { label: m.nav_customers(), href: `${base}/customers`, icon: HandshakeIcon },
		updates: { label: m.nav_updates(), href: `${base}/updates`, icon: ActivityIcon },
		members: { label: m.nav_members(), href: `${base}/settings/members`, icon: UsersIcon, tour: 'members' },
		contribution: { label: m.nav_contribution(), href: `${base}/settings/billing`, icon: HeartIcon }
	});
	const full = (keys: NavKey[]) => keys.map((k) => ({ k, ...items[k] }));
	const main = $derived(arrange('main', prefs.nav.order, prefs.nav.hidden));
	const ws = $derived(arrange('workspace', prefs.nav.order, prefs.nav.hidden));
	// "Members" lives under /settings with its sibling pages: it is current only on its own page.
	const here = (k: NavKey) => (k === 'members' ? page.url.pathname.startsWith(`${base}/settings/members`) : isActive(items[k].href, items[k].exact));

	// The project list in the person's own order. Dragging a project onto another puts it before that one; dropping on
	// the empty end of the list puts it last.
	const ordered = $derived(orderBy(workspace.projects, workspace.order));
	const listed = $derived(ordered.filter((p) => !favorites.items.some((f) => f.kind === 'project' && f.id === p.id)));
	let dragProject = $state('');
	let overProject = $state('');
	function dropProject(e: DragEvent, before: string | null) {
		e.preventDefault();
		e.stopPropagation();
		const id = dragProject;
		dragProject = overProject = '';
		if (!id || id === before) return;
		saveProjectOrder(slug, moveId(ordered.map((p) => p.id), id, before)).then((ok) => !ok && toast.error(m.fav_reorder_error()));
	}
	function overList(e: DragEvent, id: string) {
		if (!dragProject) return;
		e.preventDefault();
		overProject = id;
	}

	const isActive = (href: string, exact = false) => (exact ? page.url.pathname === href : page.url.pathname.startsWith(href));
</script>

<aside class="flex w-[250px] shrink-0 flex-col gap-3 overflow-y-auto border-r bg-card p-3 max-md:w-full max-md:border-0" aria-label={m.nav_navigation()}>
	<div class="flex h-8 items-center justify-between pl-2 pr-1">
		<span class="text-sm font-medium">Work</span>
		<span class="flex gap-0.5">
			<button class="grid size-7 place-items-center rounded-md text-muted-foreground hover:bg-foreground/[.04]" aria-label={m.nav_customize()} title={m.nav_customize()} onclick={oncustomize}><SlidersIcon class="size-4" /></button>
			<button class="grid size-7 place-items-center rounded-md text-muted-foreground hover:bg-foreground/[.04] max-md:hidden" aria-label={m.nav_toggle_sidebar()} title={m.nav_toggle_sidebar()} onclick={ontoggle}><PanelLeftIcon class="size-4" /></button>
		</span>
	</div>
	<Button variant="outline" class="w-full justify-start gap-2 bg-card" onclick={onnew} data-tour="new-work-item">
		<PlusIcon class="size-4" /> {m.nav_new_work_item()}
	</Button>

	<ul class="space-y-0.5">
		{#each full(main.shown) as it (it.k)}
			<li>
				<a href={it.href} class="flex items-center gap-2 rounded-md px-2 py-1.5 text-sm hover:bg-foreground/[.04] {here(it.k) ? 'bg-foreground/[.06] font-medium' : ''}">
					<it.icon class="size-4 text-muted-foreground" /> {it.label}
				</a>
			</li>
		{/each}
	</ul>

	<section>
		<button class="flex w-full items-center justify-between px-2 py-1 text-xs font-medium text-muted-foreground" onclick={() => (open.workspace = !open.workspace)}>
			{m.nav_workspace()}
			{#if open.workspace}<ChevronDownIcon class="size-3.5" />{:else}<ChevronRightIcon class="size-3.5" />{/if}
		</button>
		{#if open.workspace}
			{#each full(ws.shown) as it (it.k)}
				<a href={it.href} data-tour={it.tour} class="flex items-center gap-2 rounded-md px-2 py-1.5 text-sm hover:bg-foreground/[.04] {here(it.k) ? 'bg-foreground/[.06] font-medium' : ''}">
					<it.icon class="size-4 text-muted-foreground" /> {it.label}
				</a>
			{/each}
			{#if ws.more.length + main.more.length > 0}
				<button class="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-sm text-muted-foreground hover:bg-foreground/[.04]" aria-expanded={open.more} onclick={() => (open.more = !open.more)}>
					<EllipsisIcon class="size-4" /> {m.nav_more()}
				</button>
				{#if open.more}
					{#each full([...main.more, ...ws.more]) as it (it.k)}
						<a href={it.href} data-tour={it.tour} class="flex items-center gap-2 rounded-md px-2 py-1.5 pl-6 text-sm hover:bg-foreground/[.04] {here(it.k) ? 'bg-foreground/[.06] font-medium' : ''}">
							<it.icon class="size-4 text-muted-foreground" /> {it.label}
						</a>
					{/each}
				{/if}
			{/if}
		{/if}
	</section>

	<FavoritesSection {slug} bind:expanded={open.favorites} />

	<section>
		<div class="group/head flex items-center justify-between pr-1 text-xs font-medium text-muted-foreground">
			<button class="flex flex-1 items-center px-2 py-1 text-left" aria-expanded={open.projects} onclick={() => (open.projects = !open.projects)}>{m.nav_projects()}</button>
			<button class="grid size-5 place-items-center rounded hover:bg-foreground/[.06]" aria-label={m.nav_add_project()} title={m.nav_add_project()} onclick={() => goto(`${base}/projects?new=1`)} data-testid="add-project"><PlusIcon class="size-3.5" /></button>
			<button class="grid size-5 place-items-center rounded hover:bg-foreground/[.06]" aria-label={m.nav_projects()} onclick={() => (open.projects = !open.projects)}>
				{#if open.projects}<ChevronDownIcon class="size-3.5" />{:else}<ChevronRightIcon class="size-3.5" />{/if}
			</button>
		</div>
		{#if open.projects}
			<ul class="space-y-0.5" role="list" ondragover={(e) => overList(e, '')} ondrop={(e) => dropProject(e, null)}>
				{#each listed as p (p.id)}
					{@const href = `${base}/projects/${p.identifier}/work-items`}
					<li
						class="group/row relative {dragProject && overProject === p.id ? 'before:pointer-events-none before:absolute before:inset-x-1 before:-top-px before:z-20 before:h-0.5 before:rounded-full before:bg-primary' : ''} {dragProject === p.id ? 'opacity-40' : ''}"
						draggable="true"
						ondragstart={(e) => ((dragProject = p.id), e.dataTransfer?.setData('text/plain', p.id))}
						ondragend={() => (dragProject = overProject = '')}
						ondragover={(e) => overList(e, p.id)}
						ondrop={(e) => dropProject(e, p.id)}
						data-testid="project-row"
					>
						<span class="pointer-events-none absolute -left-1 top-1/2 -translate-y-1/2 text-muted-foreground opacity-0 group-hover/row:opacity-100" aria-hidden="true" title={m.fav_drag()}><GripIcon class="size-3.5" /></span>
						<a {href} draggable="false" class="flex items-center gap-2 rounded-md py-1.5 pl-2 pr-8 text-sm hover:bg-foreground/[.04] {page.url.pathname.startsWith(`${base}/projects/${p.identifier}`) ? 'bg-foreground/[.06] font-medium' : ''}">
							<span class="grid size-5 shrink-0 place-items-center rounded bg-muted text-[10px] font-semibold">{p.icon || p.identifier.slice(0, 1)}</span>
							<span class="truncate">{p.name}</span>
						</a>
						<span class="absolute right-1 top-1/2 -translate-y-1/2 opacity-0 focus-within:opacity-100 group-hover/row:opacity-100 max-md:opacity-100 has-[[data-state=open]]:opacity-100">
							<ProjectMenu {slug} project={p} align="start" class="grid size-6 place-items-center rounded text-muted-foreground hover:bg-foreground/[.08]" />
						</span>
					</li>
				{/each}
				{#if dragProject && overProject === ''}
					<li class="pointer-events-none mx-1 h-0.5 rounded-full bg-primary" aria-hidden="true"></li>
				{/if}
				{#if !workspace.loading && workspace.projects.length === 0}
					<li class="px-2 py-1 text-xs text-muted-foreground">{m.nav_no_projects()}</li>
				{/if}
			</ul>
		{/if}
	</section>
</aside>
