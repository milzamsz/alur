<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import type { Snippet } from 'svelte';
	import { goto } from '$app/navigation';
	import { client, ok } from '#lib/api';
	import { threads, loadThreads } from '#lib/ai.svelte';
	import XIcon from '@lucide/svelte/icons/x';
	import SparklesIcon from '@lucide/svelte/icons/sparkles';
	import PencilIcon from '@lucide/svelte/icons/pencil-line';
	import LightbulbIcon from '@lucide/svelte/icons/lightbulb';
	import ActivityIcon from '@lucide/svelte/icons/activity';
	import BrainIcon from '@lucide/svelte/icons/brain';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import ListIcon from '@lucide/svelte/icons/list';
	import ChartIcon from '@lucide/svelte/icons/chart-column';

	let { children }: { children: Snippet } = $props();
	const base = $derived(`/app/${page.params.ws}/ask`);
	const at = (p: string) => page.url.pathname === p || page.url.pathname.startsWith(p + '/');
	$effect(() => {
		loadThreads(page.params.ws ?? '');
	});
	async function drop(id: string, title: string) {
		void title;
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/ai/threads/{id}', { params: { path: { ws: page.params.ws ?? '', id } } }));
		} catch {
			/* it stays in the list */
		}
		await loadThreads(page.params.ws ?? '');
		if (page.url.pathname === `${base}/t/${id}`) goto(base);
	}
	// Recent conversations, grouped by how long ago they were last used.
	const recents = $derived.by(() => {
		const day = (iso: string) => {
			const d = new Date(iso);
			return new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
		};
		const now = new Date();
		const today = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
		const groups: { label: string; items: typeof threads.items }[] = [
			{ label: m.aiw_today(), items: [] },
			{ label: m.aiw_yesterday(), items: [] },
			{ label: m.aiw_earlier(), items: [] }
		];
		for (const t of threads.items) {
			const age = Math.round((today - day(t.updated_at)) / 86400000);
			groups[age <= 0 ? 0 : age === 1 ? 1 : 2].items.push(t);
		}
		return groups.filter((g) => g.items.length);
	});
	const link = 'flex h-8 items-center gap-2 rounded-md px-2 text-sm hover:bg-foreground/5';
</script>

<!-- The assistant's own space, laid out the way Plane lays out its AI: a column of places, and the page beside it. -->
<div class="flex h-full min-h-0">
	<nav class="hidden w-60 shrink-0 flex-col gap-1 overflow-y-auto border-r px-3 pb-3 pt-0 md:flex" aria-label={m.aiw_nav()}>
		<div class="-mx-3 flex h-12 shrink-0 items-center gap-2 px-5 text-sm font-medium"><SparklesIcon class="size-4" /> {m.nav_ask()}</div>
		<a class="{link} mt-1 border" href={base} data-testid="ai-new-chat"><PencilIcon class="size-4" /> {m.aiw_new_chat()}</a>
		<a class="{link} mt-2 {at(base + '/skills') ? 'bg-foreground/5 font-medium' : ''}" href="{base}/skills"><LightbulbIcon class="size-4" /> {m.aiw_skills()}</a>
		<a class="{link} {at(base + '/usage') ? 'bg-foreground/5 font-medium' : ''}" href="{base}/usage"><ActivityIcon class="size-4" /> {m.aiw_usage()}</a>
		<a class="{link} {at(base + '/analytics') ? 'bg-foreground/5 font-medium' : ''}" href="{base}/analytics"><ChartIcon class="size-4" /> {m.aia_title()}</a>
		<a class="{link} {at(base + '/memory') ? 'bg-foreground/5 font-medium' : ''}" href="{base}/memory"><BrainIcon class="size-4" /> {m.aiw_memory()}</a>
		<div class="mt-3 px-2 text-xs font-medium text-muted-foreground">{m.aiw_agents()}</div>
		<a class={link} href="{base}/agents/new"><PlusIcon class="size-4" /> {m.aiw_new_agent()}</a>
		<a class="{link} {at(base + '/agents') ? 'bg-foreground/5 font-medium' : ''}" href="{base}/agents"><ListIcon class="size-4" /> {m.aiw_all_agents()}</a>
		<div class="mt-3 px-2 text-xs font-medium text-muted-foreground">{m.aiw_recents()}</div>
		{#if threads.items.length === 0}<p class="px-2 text-xs text-muted-foreground">{m.aiw_no_threads()}</p>{/if}
		<div data-testid="threads">
			{#each recents as g (g.label)}
				<div class="mt-1 px-2 pt-1 text-[11px] text-muted-foreground">{g.label}</div>
				<ul class="space-y-0.5">
					{#each g.items as t (t.id)}
						<li class="group flex items-center rounded-md hover:bg-foreground/5 {page.url.pathname === base + '/t/' + t.id ? 'bg-foreground/5 font-medium' : ''}">
							<a class="min-w-0 flex-1 truncate px-2 py-1.5 text-sm" href="{base}/t/{t.id}" title={t.title}>{t.title}</a>
							<button class="mr-1 grid size-6 place-items-center rounded opacity-0 hover:bg-foreground/10 focus:opacity-100 group-hover:opacity-100" aria-label={m.aiw_delete_thread({ title: t.title })} onclick={() => drop(t.id, t.title)}><XIcon class="size-3.5" /></button>
						</li>
					{/each}
				</ul>
			{/each}
		</div>
	</nav>
	<div class="flex min-w-0 flex-1 flex-col">
		<!-- On a phone the list of places is a row of links above the page, and the conversations are one choice. -->
		<nav class="flex shrink-0 gap-1 overflow-x-auto border-b px-3 py-2 md:hidden" aria-label={m.aiw_nav_short()}>
			{#each [[base, m.aiw_new_chat()], [base + '/skills', m.aiw_skills()], [base + '/usage', m.aiw_usage()], [base + '/analytics', m.aia_title()], [base + '/memory', m.aiw_memory()], [base + '/agents', m.aiw_agents()]] as [href, label] (href)}
				<a class="shrink-0 rounded-full border px-3 py-1 text-xs {page.url.pathname === href ? 'bg-foreground/5 font-medium' : 'text-muted-foreground'}" {href}>{label}</a>
			{/each}
			{#if threads.items.length}
				<select class="h-7 shrink-0 rounded-full border bg-background px-2 text-xs" aria-label={m.aiw_recents()} onchange={(e) => { if (e.currentTarget.value) goto(`${base}/t/${e.currentTarget.value}`); e.currentTarget.value = ''; }}>
					<option value="">{m.aiw_recents()}</option>
					{#each threads.items as t (t.id)}<option value={t.id}>{t.title}</option>{/each}
				</select>
			{/if}
		</nav>
		<div class="min-h-0 min-w-0 flex-1">{@render children()}</div>
	</div>
</div>
