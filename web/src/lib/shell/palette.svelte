<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { goto } from '$app/navigation';
	import { workspace } from '#lib/workspace.svelte';
	import * as Dialog from '#lib/components/ui/dialog';
	import { client } from '#lib/api';

	let { open = $bindable(false), slug }: { open: boolean; slug: string } = $props();
	let q = $state('');
	let index = $state(0);

	const items = $derived([
		{ label: m.nav_home(), href: `/app/${slug}`, group: m.palette_go_to() },
		{ label: m.nav_projects(), href: `/app/${slug}/projects`, group: m.palette_go_to() },
		{ label: m.nav_drafts(), href: `/app/${slug}/drafts`, group: m.palette_go_to() },
		{ label: m.nav_your_work(), href: `/app/${slug}/my-work`, group: m.palette_go_to() },
		{ label: m.nav_stickies(), href: `/app/${slug}/stickies`, group: m.palette_go_to() },
		{ label: m.nav_initiatives(), href: `/app/${slug}/initiatives`, group: m.palette_go_to() },
		{ label: m.nav_teamspaces(), href: `/app/${slug}/teamspaces`, group: m.palette_go_to() },
		{ label: m.nav_analytics(), href: `/app/${slug}/analytics`, group: m.palette_go_to() },
		{ label: m.nav_dashboards(), href: `/app/${slug}/dashboards`, group: m.palette_go_to() },
		{ label: m.nav_customers(), href: `/app/${slug}/customers`, group: m.palette_go_to() },
		{ label: m.nav_updates(), href: `/app/${slug}/updates`, group: m.palette_go_to() },
		{ label: m.nav_ask(), href: `/app/${slug}/ask`, group: m.palette_go_to() },
		{ label: m.nav_settings(), href: `/app/${slug}/settings`, group: m.palette_go_to() },
		...workspace.projects.map((p) => ({ label: m.palette_project_work_items({ name: p.name }), href: `/app/${slug}/projects/${p.identifier}/work-items`, group: m.palette_projects() }))
	]);
	// Pages and projects are matched here. What is written inside work items and pages is asked of the server once
	// two letters are typed; an answer to an older word is dropped.
	type Hit = { label: string; href: string; group: string };
	let found = $state<Hit[]>([]);
	let asked = 0;
	const jump = (h: { kind: string; id: string; project_id: string | null; identifier: string; title: string }): Hit | null => {
		const project = workspace.projects.find((p) => p.id === h.project_id);
		if (h.kind === 'project') return { label: h.title, href: `/app/${slug}/projects/${h.identifier}/work-items`, group: m.palette_projects() };
		if (h.kind === 'page') return { label: h.title, href: project ? `/app/${slug}/projects/${project.identifier}/pages?page=${h.id}` : `/app/${slug}/wiki?page=${h.id}`, group: m.palette_group_pages() };
		const at = h.identifier.lastIndexOf('-');
		if (!project || at < 0) return null;
		return { label: `${h.identifier} ${h.title}`, href: `/app/${slug}/projects/${project.identifier}/work-items?peek=${h.identifier.slice(at + 1)}`, group: m.palette_group_work_items() };
	};
	$effect(() => {
		const word = q.trim();
		if (!open || word.length < 2) {
			found = [];
			return;
		}
		const mine = ++asked;
		const t = setTimeout(async () => {
			const { data } = await client.GET('/api/v2/workspaces/{ws}/search', { params: { path: { ws: slug }, query: { q: word } } });
			if (mine !== asked) return;
			found = (data?.items ?? []).map(jump).filter((h): h is Hit => h !== null);
		}, 200);
		return () => clearTimeout(t);
	});
	const results = $derived.by((): Hit[] => {
		const word = q.trim().toLowerCase();
		const near = items.filter((i) => i.label.toLowerCase().includes(word));
		const seen = new Set(near.map((i) => i.href));
		return [...near, ...found.filter((h) => !seen.has(h.href))];
	});

	$effect(() => {
		if (open) {
			q = '';
			index = 0;
		}
	});
	$effect(() => {
		void q;
		index = 0;
	});

	function go(i: number) {
		const r = results[i];
		if (!r) return;
		open = false;
		goto(r.href);
	}
	function key(e: KeyboardEvent) {
		if (e.key === 'ArrowDown') (e.preventDefault(), (index = Math.min(index + 1, results.length - 1)));
		else if (e.key === 'ArrowUp') (e.preventDefault(), (index = Math.max(index - 1, 0)));
		else if (e.key === 'Enter') (e.preventDefault(), go(index));
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="top-[20%] max-w-xl translate-y-0 gap-0 p-0" showCloseButton={false}>
		<Dialog.Title class="sr-only">{m.palette_title()}</Dialog.Title>
		<Dialog.Description class="sr-only">{m.palette_description()}</Dialog.Description>
		<input
			class="w-full border-b bg-transparent px-4 py-3 text-sm outline-none"
			placeholder={m.palette_placeholder()}
			aria-label={m.palette_title()}
			role="combobox"
			aria-expanded="true"
			aria-controls="palette-results"
			aria-activedescendant={results.length ? 'palette-option-' + index : undefined}
			bind:value={q}
			onkeydown={key}
		/>
		<ul id="palette-results" class="max-h-72 overflow-y-auto p-1" role="listbox" aria-label={m.palette_results()}>
			{#each results as r, i (r.href)}
				<!-- svelte-ignore a11y_click_events_have_key_events -- the keyboard works from the combobox input above -->
				<li id="palette-option-{i}" role="option" aria-selected={i === index} class="flex w-full cursor-pointer items-center justify-between rounded-md px-3 py-2 text-left text-sm {i === index ? 'bg-accent' : ''}" onmousemove={() => (index = i)} onclick={() => go(i)}>
					<span>{r.label}</span><span class="text-xs text-muted-foreground">{r.group}</span>
				</li>
			{:else}
				<li class="px-3 py-6 text-center text-sm text-muted-foreground" role="presentation">{m.palette_no_results()}</li>
			{/each}
		</ul>
	</Dialog.Content>
</Dialog.Root>
