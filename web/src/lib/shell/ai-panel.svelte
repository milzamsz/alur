<script lang="ts">
	import XIcon from '@lucide/svelte/icons/x';
	import HistoryIcon from '@lucide/svelte/icons/history';
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import * as Sheet from '#lib/components/ui/sheet';
	import Chat from '#lib/ai/chat.svelte';
	import * as Popover from '#lib/components/ui/popover';
	import { assistant, loadThreads, threads } from '#lib/ai.svelte';

	let { open = $bindable(false), slug }: { open: boolean; slug: string } = $props();
	// The recent conversations are listed when the panel opens, so the history is current.
	$effect(() => {
		if (open) loadThreads(slug);
	});
	let historyOpen = $state(false);
	const openThread = (id: string) => {
		assistant.thread = id;
		fresh++;
		historyOpen = false;
	};
	const newChat = () => {
		assistant.thread = null;
		fresh++;
	};
	const when = (iso: string) => new Date(iso).toLocaleDateString(undefined, { day: 'numeric', month: 'short' });
	// On a wiki or project page the assistant reads that page first: the address says which one is open.
	const onPage = $derived(page.url.searchParams.get('page'));
	const here = $derived(onPage && /^[0-9a-f-]{36}$/.test(onPage) ? onPage : null);
	let fresh = $state(0); // a new conversation is a new Chat
	// On a wide screen the panel sits beside the page and pushes it, as Plane's does; on a narrow one it is a sheet over it.
	let wide = $state(false);
	$effect(() => {
		const q = window.matchMedia('(min-width: 768px)');
		wide = q.matches;
		const on = () => (wide = q.matches);
		q.addEventListener('change', on);
		return () => q.removeEventListener('change', on);
	});
</script>

<svelte:window onkeydown={(e) => wide && open && e.key === 'Escape' && !document.querySelector('[role=dialog]') && (open = false)} />

<!-- The earlier conversations of the person, most recent first; picking one opens it in the panel. -->
{#snippet history()}
	<Popover.Root bind:open={historyOpen}>
		<Popover.Trigger class="grid size-7 place-items-center rounded-md border hover:bg-foreground/5" data-testid="ai-history" aria-label={m.aiw_history()} title={m.aiw_history()}><HistoryIcon class="size-3.5" aria-hidden="true" /></Popover.Trigger>
		<Popover.Content align="start" class="w-72 p-1">
			{#if threads.items.length}
				<ul class="max-h-80 overflow-y-auto">
					{#each threads.items as t (t.id)}
						<li>
							<button type="button" class="flex w-full items-center justify-between gap-2 rounded-md px-2 py-1.5 text-left text-sm hover:bg-accent {assistant.thread === t.id ? 'font-medium' : ''}" onclick={() => openThread(t.id)}>
								<span class="truncate">{t.title || '—'}</span>
								<span class="shrink-0 text-xs text-muted-foreground">{when(t.updated_at)}</span>
							</button>
						</li>
					{/each}
				</ul>
			{:else}
				<p class="px-2 py-3 text-sm text-muted-foreground">{m.aiw_history_none()}</p>
			{/if}
		</Popover.Content>
	</Popover.Root>
{/snippet}

{#if wide && open}
	<aside class="flex h-full w-[400px] shrink-0 flex-col border-l bg-background" aria-label={m.nav_ask()} data-testid="ai-docked">
		<div class="flex items-center gap-2 border-b px-4 py-3">
			<h2 class="text-sm font-medium">{m.nav_ask()}</h2>
			<button type="button" class="ml-auto rounded-md border px-2 py-1 text-xs hover:bg-foreground/5" onclick={newChat}>{m.aiw_new_chat()}</button>
			{@render history()}
			<a class="text-xs text-muted-foreground hover:underline" href="/app/{slug}/ask" onclick={() => (open = false)}>{m.nav_ask()}</a>
			<button type="button" class="grid size-7 place-items-center rounded-md hover:bg-foreground/5" aria-label={m.ps_close()} onclick={() => (open = false)}><XIcon class="size-3.5" aria-hidden="true" /></button>
		</div>
		<div class="min-h-0 flex-1 overflow-y-auto p-4" data-testid="ai-panel">
			{#key `${fresh}:${here}`}<Chat {slug} thread={assistant.thread} page={here} suggestions={here ? [m.aiw_s_page()] : [m.aiw_s1(), m.aiw_s2()]} />{/key}
		</div>
	</aside>
{/if}

<!-- The assistant in a panel over whatever the person is doing, the way Plane has it. -->
<Sheet.Root open={open && !wide} onOpenChange={(v) => (open = v)}>
	<Sheet.Content side="right" class="w-full gap-0 sm:max-w-md">
		<Sheet.Header class="border-b">
			<Sheet.Title>{m.nav_ask()}</Sheet.Title>
			<Sheet.Description class="text-xs">{m.ai_hint()}</Sheet.Description>
		</Sheet.Header>
		<div class="flex items-center gap-2 border-b px-4 py-2 text-xs">
			<button type="button" class="rounded-md border px-2 py-1 hover:bg-foreground/5" onclick={newChat}>{m.aiw_new_chat()}</button>
			{@render history()}
			<a class="ml-auto text-muted-foreground hover:underline" href="/app/{slug}/ask" onclick={() => (open = false)}>{m.nav_ask()}</a>
		</div>
		<div class="flex-1 overflow-y-auto p-4" data-testid="ai-panel">
			{#key `${fresh}:${here}`}<Chat {slug} thread={assistant.thread} page={here} suggestions={here ? [m.aiw_s_page()] : [m.aiw_s1(), m.aiw_s2()]} />{/key}
		</div>
	</Sheet.Content>
</Sheet.Root>
