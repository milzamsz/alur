<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { inbox, loadInbox, markAllRead, markRead } from '#lib/inbox.svelte';
	import { Button } from '#lib/components/ui/button';
	import type { Notification } from '#lib/types';
	import { onMount } from 'svelte';
	import InboxIcon from '@lucide/svelte/icons/inbox';
	import { getLocale } from '#lib/paraglide/runtime.js';

	const slug = $derived(page.params.ws ?? '');
	let unreadOnly = $state(false);
	const shown = $derived(unreadOnly ? inbox.items.filter((n) => !n.read_at) : inbox.items);

	onMount(() => loadInbox(slug));

	const verb = (n: Notification) => (n.kind === 'assigned' ? m.inbox_assigned_you : n.kind === 'mention' ? m.inbox_mentioned_you : m.inbox_commented_on);
	const when = (iso: string) => new Intl.DateTimeFormat(getLocale(), { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }).format(new Date(iso));

	async function open(n: Notification) {
		if (!n.read_at) await markRead(slug, n.id);
		const code = n.identifier.slice(0, n.identifier.lastIndexOf('-'));
		const seq = n.identifier.slice(n.identifier.lastIndexOf('-') + 1);
		goto(`/app/${slug}/projects/${code}/work-items?peek=${seq}`);
	}
</script>

<div class="flex h-full flex-col">
	<header class="flex h-12 shrink-0 items-center justify-between border-b px-4">
		<span class="text-sm font-medium">{m.nav_inbox()} {#if inbox.unread}<span class="ml-1 rounded bg-primary px-1.5 text-xs text-primary-foreground" data-testid="unread">{inbox.unread}</span>{/if}</span>
		<div class="flex items-center gap-2">
			<label class="flex items-center gap-2 text-sm text-muted-foreground"><input type="checkbox" bind:checked={unreadOnly} /> {m.inbox_unread_only()}</label>
			<Button size="sm" variant="outline" disabled={!inbox.unread} onclick={() => markAllRead(slug)}>{m.inbox_mark_all()}</Button>
		</div>
	</header>
	<ul class="flex-1 divide-y overflow-y-auto">
		{#each shown as n (n.id)}
			<li>
				<button class="flex w-full items-start gap-3 px-4 py-3 text-left text-sm hover:bg-accent/50" onclick={() => open(n)}>
					<span class="mt-1.5 size-2 shrink-0 rounded-full {n.read_at ? 'bg-transparent' : 'bg-primary'}" aria-label={n.read_at ? m.inbox_read() : m.inbox_unread()}></span>
					<span class="min-w-0 flex-1">
						<span class="{n.read_at ? 'text-muted-foreground' : 'font-medium'}">{verb(n)({ who: n.actor_email || m.inbox_someone(), item: n.identifier })}</span>
						<span class="block truncate text-muted-foreground">{n.title}</span>
					</span>
					<span class="shrink-0 text-xs text-muted-foreground">{when(n.created_at)}</span>
				</button>
			</li>
		{:else}
			<li class="flex flex-col items-center gap-3 px-4 py-20 text-center text-sm text-muted-foreground"><InboxIcon class="size-8 opacity-50" aria-hidden="true" />{unreadOnly ? m.inbox_none_unread() : m.inbox_empty()}</li>
		{/each}
	</ul>
</div>

<svelte:head>
	<title>{m.title_inbox()}</title>
</svelte:head>
