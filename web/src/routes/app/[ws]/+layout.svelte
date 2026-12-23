<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { ApiError } from '#lib/api';
	import { loadSession, session } from '#lib/session.svelte';
	import { loadProjects, loadProjectOrder, workspace } from '#lib/workspace.svelte';
	import { billing, loadBilling } from '#lib/billing.svelte';
	import { connectLive, disconnectLive, onLive } from '#lib/live.svelte';
	import { onDestroy, tick } from 'svelte';
	import PanelLeftIcon from '@lucide/svelte/icons/panel-left';
	import Rail from '#lib/shell/rail.svelte';
	import Sidebar from '#lib/shell/sidebar.svelte';
	import Topbar from '#lib/shell/topbar.svelte';
	import AiPanel from '#lib/shell/ai-panel.svelte';
	import ShortcutsHelp from '#lib/shortcuts/help.svelte';
	import { createMatcher } from '#lib/shortcuts/match';
	import Palette from '#lib/shell/palette.svelte';
	import CustomizeNav from '#lib/shell/customize-nav.svelte';
	import StickiesPanel from '#lib/shell/stickies-panel.svelte';
	import CreateModal from '#lib/work-items/create-modal.svelte';
	import { openNewItem } from '#lib/new-item.svelte';
	import { loadPreferences } from '#lib/preferences.svelte';
	import { loadFavorites } from '#lib/favorites.svelte';
	import type { NavKey } from '#lib/nav-model';
	import { onMount } from 'svelte';

	let { children } = $props();
	const slug = $derived(page.params.ws ?? '');
	let ready = $state(false);
	let paletteOpen = $state(false);
	let aiOpen = $state(false);
	let navOpen = $state(false);
	let customizeOpen = $state(false);
	let stickiesOpen = $state(false);
	// The sidebar can be folded away to leave only the rail; the choice is kept in this browser.
	let folded = $state(false);
	// The assistant's space has a list of its own, so the places list gives way to it there, unless the person opens it.
	const onAsk = $derived(page.url.pathname.startsWith(`/app/${slug}/ask`));
	let askShowsPlaces = $state(false);
	$effect(() => {
		if (!onAsk) askShowsPlaces = false;
	});
	const isFolded = $derived(folded || (onAsk && !askShowsPlaces));
	const FOLD_KEY = 'alur.sidebar';
	function setFolded(v: boolean) {
		folded = v;
		try {
			localStorage.setItem(FOLD_KEY, v ? 'folded' : 'open');
		} catch {
			/* a browser that will not keep it just starts open next time */
		}
	}
	const navNames = $derived<Record<NavKey, string>>({ home: m.nav_home(), inbox: m.nav_inbox(), drafts: m.nav_drafts(), 'my-work': m.nav_your_work(), stickies: m.nav_stickies(), ask: m.nav_ask(), projects: m.nav_projects(), views: m.nav_views(), analytics: m.nav_analytics(), dashboards: m.nav_dashboards(), cycles: m.nav_active_cycles(), initiatives: m.nav_initiatives(), teamspaces: m.nav_teamspaces(), customers: m.nav_customers(), updates: m.nav_updates(), members: m.nav_members(), contribution: m.nav_contribution() });
	// On a narrow screen the places list is a sheet over the page; choosing a place closes it.
	$effect(() => {
		void page.url.pathname;
		navOpen = false;
	});

	onMount(async () => {
		if (!session.loaded && !(await loadSession())) return goto('/auth', { replaceState: true });
		if (!session.me) return goto('/auth', { replaceState: true });
		try {
			await loadProjects(slug);
		} catch (e) {
			if (e instanceof ApiError && e.status === 404) return goto('/', { replaceState: true });
			throw e;
		}
		await Promise.all([loadBilling(slug), loadPreferences(slug), loadFavorites(slug), loadProjectOrder(slug)]);
		try {
			folded = localStorage.getItem(FOLD_KEY) === 'folded';
		} catch {
			/* open */
		}
		ready = true;
	});

	// Live updates for as long as a workspace is open. Someone who is removed from it is sent away.
	$effect(() => {
		if (!ready || !slug) return;
		connectLive(slug);
		return onLive((e) => {
			if (e.type === 'revoked') goto('/', { replaceState: true });
			if (e.type.startsWith('contribution.') || e.type === 'resync') loadBilling(slug);
			if (e.type === 'project.created' || e.type === 'project.updated' || e.type === 'resync') loadProjects(slug).catch(() => {});
		});
	});
	onDestroy(disconnectLive);

	$effect(() => {
		if (ready && slug && workspace.slug !== slug) {
			loadProjects(slug);
			loadBilling(slug);
			loadPreferences(slug);
		}
	});

	// The keys: shortcuts/map.ts says which key does what, and the matcher reads each press against it.
	const press = createMatcher();
	let helpOpen = $state(false);
	function onkey(e: KeyboardEvent) {
		const t = e.target as HTMLElement | null;
		const action = press({
			key: e.key,
			mod: e.metaKey || e.ctrlKey,
			alt: e.altKey,
			shift: e.shiftKey,
			typing: !!t && (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName)),
			dialog: !!document.querySelector('[role=dialog], [role=alertdialog]')
		});
		if (!action) return;
		e.preventDefault();
		if (action.kind === 'palette') paletteOpen = !paletteOpen;
		else if (action.kind === 'help') helpOpen = !helpOpen;
		else if (action.kind === 'sidebar') (isFolded ? (setFolded(false), (askShowsPlaces = true)) : (setFolded(true), (askShowsPlaces = false)));
		else if (action.kind === 'assistant') aiOpen = !aiOpen;
		else if (action.kind === 'create') openNew();
		else if (action.kind === 'pick') {
			const row = [...document.querySelectorAll<HTMLElement>('[data-row]')].find((r) => r.contains(document.activeElement));
			row?.querySelector<HTMLElement>('[data-pick]')?.click();
		}
		else if (action.kind === 'row') {
			// j and k walk the rows of the list on the page (a row marks itself with data-row); Enter then opens the one in focus
			const rows = [...document.querySelectorAll<HTMLElement>('[data-row]')];
			if (!rows.length) return;
			const at = rows.findIndex((r) => r.contains(document.activeElement));
			const next = rows[Math.min(rows.length - 1, Math.max(0, at < 0 ? (action.by > 0 ? 0 : rows.length - 1) : at + action.by))];
			(next.querySelector('button, a') as HTMLElement | null)?.focus();
			next.scrollIntoView({ block: 'nearest' });
		}
		else goto(`/app/${slug}${action.to}`);
	}

	// Folded, the button that opens the sidebar again sits in the top left corner of the page, where its header is.
	// The header that starts at the top of the page leaves room for it.
	let mainEl = $state<HTMLElement | null>(null);
	$effect(() => {
		const el = mainEl;
		if (!el) return;
		void isFolded;
		void page.url.pathname;
		const clear = () => el.querySelectorAll<HTMLElement>('[data-fold-pad]').forEach((h) => (h.style.paddingLeft = '', h.removeAttribute('data-fold-pad')));
		const apply = () => {
			clear();
			if (!isFolded || window.innerWidth < 768) return;
			const box = el.getBoundingClientRect();
			for (const h of el.querySelectorAll<HTMLElement>('.h-12, [data-fold-room]')) {
				// the header in the top left corner of the page: its column is the first one, even when it is a list beside the text
				const r = h.getBoundingClientRect();
				if (Math.abs(r.top - box.top) > 3 || Math.abs(r.left - box.left) > 3) continue;
				h.style.paddingLeft = '3rem';
				h.setAttribute('data-fold-pad', '');
			}
		};
		let frame = 0;
		const later = () => {
			cancelAnimationFrame(frame);
			frame = requestAnimationFrame(apply);
		};
		tick().then(later);
		const watch = new MutationObserver(later);
		watch.observe(el, { childList: true, subtree: true });
		return () => {
			watch.disconnect();
			cancelAnimationFrame(frame);
			clear();
		};
	});

	function openNew() {
		const inProject = page.url.pathname.match(/\/projects\/([^/]+)/);
		openNewItem(inProject?.[1] ?? '');
	}
</script>

<svelte:window onkeydown={onkey} />

{#if ready}
	<div class="flex h-screen flex-col bg-shell">
		<Topbar {slug} onsearch={() => (paletteOpen = true)} onmenu={() => (navOpen = !navOpen)} onstickies={() => (stickiesOpen = !stickiesOpen)} onai={() => (aiOpen = !aiOpen)} menuOpen={navOpen} />
		<div class="flex min-h-0 flex-1">
			<div class="min-h-0 md:flex {navOpen ? 'fixed inset-x-0 bottom-0 top-12 z-40 flex overflow-y-auto bg-background' : 'hidden'}">
				<Rail {slug} onhelp={() => (helpOpen = true)} />
				<div class="contents {isFolded ? 'md:hidden' : ''}"><Sidebar {slug} onnew={openNew} oncustomize={() => ((customizeOpen = true), (navOpen = false))} ontoggle={() => setFolded(true)} /></div>
			</div>
			<main bind:this={mainEl} class="relative flex min-w-0 flex-1 flex-col overflow-hidden bg-card">
				{#if isFolded}
					<button class="absolute left-2.5 top-2 z-10 hidden size-8 place-items-center rounded-md text-muted-foreground hover:bg-foreground/5 md:grid" aria-label={m.nav_show_sidebar()} title={m.nav_show_sidebar()} onclick={() => (setFolded(false), (askShowsPlaces = true))} data-testid="unfold"><PanelLeftIcon class="size-4" /></button>
				{/if}
				{#if billing.status?.enforced && (billing.status.status === 'grace' || billing.status.status === 'read_only')}
					<p class="shrink-0 border-b px-4 py-2 text-sm {billing.status.status === 'read_only' ? 'bg-destructive/10 text-destructive' : 'bg-amber-50 text-amber-900'}" role="status" data-testid="billing-banner">
						{#if billing.status.status === 'read_only'}
							{m.banner_read_only()}
						{:else}
							{m.banner_grace({ date: billing.status.read_only_from })}
						{/if}
						<a class="font-medium underline" href="/app/{slug}/settings/billing">{m.banner_contribute()}</a>
					</p>
				{/if}
				<div class="min-h-0 flex-1 overflow-hidden">{@render children()}</div>
			</main>
			<AiPanel bind:open={aiOpen} {slug} />
		</div>
	</div>
	<Palette bind:open={paletteOpen} {slug} />
	<ShortcutsHelp bind:open={helpOpen} />
	<CustomizeNav bind:open={customizeOpen} {slug} names={navNames} />
	<CreateModal {slug} />
	<StickiesPanel bind:open={stickiesOpen} {slug} />
{:else}
	<p class="p-8 text-sm text-muted-foreground">{m.common_loading()}</p>
{/if}
