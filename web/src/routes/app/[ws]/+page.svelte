<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { session } from '#lib/session.svelte';
	import { workspace } from '#lib/workspace.svelte';
	import { prefs } from '#lib/preferences.svelte';
	import { arrangeWidgets, type WidgetKey } from '#lib/home-model';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import Checklist from '#lib/onboarding/checklist.svelte';
	import Quicklinks from '#lib/home/quicklinks.svelte';
	import Recents from '#lib/home/recents.svelte';
	import StickiesWidget from '#lib/home/stickies-widget.svelte';
	import ManageWidgets from '#lib/home/manage-widgets.svelte';
	import { Button } from '#lib/components/ui/button';
	import LayoutGridIcon from '@lucide/svelte/icons/layout-grid';
	import { onMount } from 'svelte';

	const slug = $derived(page.params.ws ?? '');
	let now = $state(new Date());
	onMount(() => {
		const t = setInterval(() => (now = new Date()), 30_000);
		return () => clearInterval(t);
	});
	const hour = $derived(now.getHours());
	const greeting = $derived(hour < 12 ? m.home_morning() : hour < 18 ? m.home_afternoon() : m.home_evening());
	const name = $derived(session.me?.name || session.me?.email.split('@')[0] || '');
	const when = $derived(
		m.home_now({
			day: new Intl.DateTimeFormat(getLocale(), { weekday: 'long', month: 'short', day: 'numeric' }).format(now),
			time: new Intl.DateTimeFormat(getLocale(), { hour: '2-digit', minute: '2-digit' }).format(now)
		})
	);

	let manageOpen = $state(false);
	const names = $derived<Record<WidgetKey, string>>({ onboarding: m.hw_onboarding(), quicklinks: m.hw_quicklinks(), recents: m.hw_recents(), stickies: m.hw_stickies(), projects: m.hw_projects() });
	const shown = $derived(arrangeWidgets(prefs.home.order, prefs.home.hidden).shown);
</script>

<div class="flex h-full flex-col">
	<header class="flex h-12 items-center justify-between border-b px-4 text-sm">
		<span class="font-medium">{m.nav_home()}</span>
		<Button variant="outline" size="sm" onclick={() => (manageOpen = true)}><LayoutGridIcon class="size-3.5" /> {m.home_manage()}</Button>
	</header>
	<div class="flex-1 overflow-y-auto">
		<div class="mx-auto max-w-4xl px-6 py-10">
			<h1 class="text-center text-2xl font-semibold">{greeting}, {name}</h1>
			<p class="mb-8 mt-1 text-center text-sm text-muted-foreground" data-testid="now">{when}</p>

			<div class="space-y-10">
				{#each shown as k (k)}
					{#if k === 'onboarding'}
						<Checklist {slug} />
					{:else if k === 'quicklinks'}
						<Quicklinks {slug} />
					{:else if k === 'recents'}
						<Recents {slug} />
					{:else if k === 'stickies'}
						<StickiesWidget {slug} />
					{:else if k === 'projects'}
						<section aria-labelledby="hw-pr">
							<h2 id="hw-pr" class="mb-3 text-sm font-medium">{m.hw_projects()}</h2>
							<div class="grid gap-3 sm:grid-cols-2">
								{#each workspace.projects as p (p.id)}
									<a href="/app/{slug}/projects/{p.identifier}/work-items" class="rounded-lg border p-4 hover:bg-accent">
										<div class="flex items-center gap-2">
											<span class="grid size-6 place-items-center rounded bg-muted text-xs font-semibold">{p.icon || p.identifier.slice(0, 1)}</span>
											<span class="font-medium">{p.name}</span>
										</div>
										<p class="mt-2 text-xs text-muted-foreground">{p.identifier}{p.visibility === 'private' ? ' · ' + m.common_private() : ''}</p>
									</a>
								{:else}
									<p class="text-sm text-muted-foreground">{m.home_no_projects()} <a class="underline" href="/app/{slug}/projects">{m.home_create_one()}</a>.</p>
								{/each}
							</div>
						</section>
					{/if}
				{/each}
			</div>
		</div>
	</div>
</div>

<ManageWidgets bind:open={manageOpen} {slug} names={names} />

<svelte:head>
	<title>{m.title_home()}</title>
</svelte:head>
