<script lang="ts">
	import WorkspaceMark from './workspace-mark.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { goto } from '$app/navigation';
	import { session } from '#lib/session.svelte';
	import { inbox, loadInbox } from '#lib/inbox.svelte';
	import { live, onLive } from '#lib/live.svelte';
	import { onMount } from 'svelte';
	import ThemeToggle from './theme-toggle.svelte';
	import SparklesIcon from '@lucide/svelte/icons/sparkles';
	import StickyNoteIcon from '@lucide/svelte/icons/sticky-note';
	import BellIcon from '@lucide/svelte/icons/inbox';
	import MenuIcon from '@lucide/svelte/icons/menu';
	import SearchIcon from '@lucide/svelte/icons/search';
	import ChevronDownIcon from '@lucide/svelte/icons/chevron-down';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu';

	let { slug, onsearch, onmenu, onstickies, onai, menuOpen = false }: { slug: string; onsearch: () => void; onmenu: () => void; onstickies: () => void; onai: () => void; menuOpen?: boolean } = $props();
	const current = $derived(session.workspaces.find((w) => w.slug === slug));

	// The event stream says when the inbox changed. While it is down, poll lightly instead.
	onMount(() => {
		loadInbox(slug).catch(() => {});
		const t = setInterval(() => !live.connected && loadInbox(slug).catch(() => {}), 30000);
		const off = onLive((e) => {
			if (e.type === 'notification.created' || e.type === 'resync') loadInbox(slug).catch(() => {});
		});
		return () => {
			clearInterval(t);
			off();
		};
	});

</script>

<header class="flex h-12 shrink-0 items-center gap-2 px-3 md:grid md:grid-cols-[1fr_minmax(0,28rem)_1fr] md:gap-4">
	<button class="grid size-8 shrink-0 place-items-center rounded-md hover:bg-foreground/5 md:hidden" aria-label={m.nav_navigation()} aria-expanded={menuOpen} onclick={onmenu}><MenuIcon class="size-5" /></button>
	<DropdownMenu.Root>
		<DropdownMenu.Trigger class="flex w-fit min-w-0 items-center gap-2 rounded-md px-2 py-1 text-sm font-medium hover:bg-foreground/5 max-md:max-w-32">
			<WorkspaceMark name={current?.name ?? slug} emoji={current?.logo_emoji} color={current?.logo_color} />
			<span class="truncate">{current?.name ?? slug}</span>
			<ChevronDownIcon class="size-4 text-muted-foreground" />
		</DropdownMenu.Trigger>
		<DropdownMenu.Content align="start" class="w-56">
			{#each session.workspaces as w (w.id)}
				<DropdownMenu.Item onclick={() => goto(`/app/${w.slug}`)}><WorkspaceMark name={w.name} emoji={w.logo_emoji} color={w.logo_color} size="size-5" />{w.name}</DropdownMenu.Item>
			{/each}
			<DropdownMenu.Separator />
			<DropdownMenu.Item onclick={() => goto('/workspaces/new')}>{m.topbar_create_workspace()}</DropdownMenu.Item>
		</DropdownMenu.Content>
	</DropdownMenu.Root>

	<button
		class="flex h-8 min-w-0 flex-1 items-center gap-2 rounded-md border bg-card px-3 text-sm text-muted-foreground hover:bg-foreground/5 max-md:size-8 max-md:flex-none max-md:justify-center max-md:px-0"
		onclick={onsearch}
	>
		<SearchIcon class="size-4" /> <span class="flex-1 text-left max-md:sr-only">{m.topbar_search()}</span>
		<kbd class="hidden rounded border px-1.5 text-[10px] md:inline">⌘K</kbd>
	</button>

	<div class="flex shrink-0 items-center justify-end gap-2 max-md:ml-auto">
		<button class="flex h-8 items-center gap-1.5 rounded-md px-2 text-sm hover:bg-foreground/5 max-md:size-8 max-md:justify-center max-md:px-0" aria-label={m.aiw_button()} title={m.nav_ask()} onclick={onai} data-testid="ai-open"><SparklesIcon class="size-4" /><span class="max-md:hidden">{m.aiw_button()}</span></button>
		<button class="grid size-8 place-items-center rounded-md hover:bg-foreground/5" aria-label={m.st_panel()} title={m.st_title()} onclick={onstickies}><StickyNoteIcon class="size-4" /></button>
		<a href="/app/{slug}/inbox" class="relative grid size-8 place-items-center rounded-md hover:bg-foreground/5" aria-label={inbox.unread ? m.topbar_inbox_unread({ count: inbox.unread }) : m.topbar_inbox()} title={m.topbar_inbox()}>
			<BellIcon class="size-4" />
			{#if inbox.unread}<span class="absolute -right-0.5 -top-0.5 grid min-w-4 place-items-center rounded-full bg-primary px-1 text-[10px] leading-4 text-primary-foreground">{inbox.unread > 99 ? '99+' : inbox.unread}</span>{/if}
		</a>
		<ThemeToggle />
	</div>
</header>
