<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import { coverOf, background } from '#lib/projects/covers';
	import type { components } from '#lib/api/schema';

	type Published = components['schemas']['PublishedProject'];
	// A page anyone with the link may open, with no account: a project's columns and open work items, read-only. It talks to
	// the public route only, which never sends people, comments or the text of items.
	const token = $derived(page.params.token ?? '');
	let project = $state<Published | null>(null);
	let missing = $state(false);

	onMount(async () => {
		try {
			const r = await fetch(`/api/v2/public/projects/${encodeURIComponent(token)}`);
			if (r.ok) project = await r.json();
			else missing = true;
		} catch {
			missing = true;
		}
	});
	const priority: Record<string, string> = { urgent: 'text-red-600', high: 'text-orange-600', medium: 'text-amber-600', low: 'text-blue-600', none: 'text-muted-foreground' };
	const label = (p: string) => ({ urgent: m.priority_urgent(), high: m.priority_high(), medium: m.priority_medium(), low: m.priority_low(), none: m.priority_none() })[p] ?? p;
	const columns = $derived(project ? project.states.map((s) => ({ ...s, items: project!.items.filter((i) => i.state === s.name) })) : []);
</script>

<svelte:head>
	<title>{project ? project.name : m.pub_page_title()}</title>
	<meta name="robots" content="noindex" />
</svelte:head>

<main class="mx-auto min-h-screen max-w-5xl px-4 py-8">
	{#if project}
		<div class="mb-6 h-24 rounded-xl" style="background:{background(coverOf(project))}" aria-hidden="true"></div>
		<header class="mb-6">
			<p class="text-xs text-muted-foreground">{project.workspace}</p>
			<h1 class="text-2xl font-semibold">{project.icon} {project.name} <span class="text-sm font-normal text-muted-foreground">{project.identifier}</span></h1>
			{#if project.description}<p class="mt-2 max-w-2xl text-sm text-muted-foreground">{project.description}</p>{/if}
			<p class="mt-2 text-xs text-muted-foreground">{m.pub_read_only()}</p>
		</header>
		<div class="grid gap-4 md:grid-cols-2 lg:grid-cols-3" data-testid="published-board">
			{#each columns as col (col.name)}
				<section class="rounded-lg border" aria-label={col.name}>
					<h2 class="flex items-center gap-2 border-b px-3 py-2 text-sm font-medium"><span class="size-2.5 rounded-full" style="background:{col.color || '#a1a1aa'}"></span>{col.name} <span class="text-xs text-muted-foreground">{col.items.length}</span></h2>
					<ul class="divide-y">
						{#each col.items as it (it.identifier)}
							<li class="flex items-baseline gap-2 px-3 py-2 text-sm"><span class="text-xs text-muted-foreground">{it.identifier}</span><span class="min-w-0 flex-1">{it.title}</span><span class="text-xs {priority[it.priority] ?? ''}">{it.priority === 'none' ? '' : label(it.priority)}</span></li>
						{:else}
							<li class="px-3 py-3 text-xs text-muted-foreground">{m.pub_empty()}</li>
						{/each}
					</ul>
				</section>
			{/each}
		</div>
		{#if project.truncated}<p class="mt-4 text-xs text-muted-foreground">{m.pub_truncated()}</p>{/if}
	{:else if missing}
		<p class="mt-24 text-center text-sm text-muted-foreground" data-testid="published-missing">{m.pub_missing()}</p>
	{/if}
</main>
