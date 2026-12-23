<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { workspace } from '#lib/workspace.svelte';
	import { visit } from '#lib/recents';
	import StarButton from '#lib/shell/star-button.svelte';

	let { children } = $props();
	const slug = $derived(page.params.ws ?? '');
	const ref = $derived(page.params.ref ?? '');
	const project = $derived(workspace.projects.find((p) => p.identifier.toLowerCase() === ref.toLowerCase()));

	// opening a project is remembered, so Home can offer it again
	$effect(() => {
		if (project) visit(slug, 'project', project.id);
	});

	// A section is a tab only when the project has the feature on, under the name the project gave it.
	const tabs = $derived.by(() => {
		const f = project?.features ?? {};
		const label = (k: string, d: string) => project?.feature_labels?.[k] || d;
		return [
			{ slug: 'overview', label: m.nav_overview(), on: true },
			{ slug: 'work-items', label: m.nav_work_items(), on: true },
			{ slug: 'cycles', label: label('cycles', m.nav_cycles()), on: f.cycles },
			{ slug: 'modules', label: label('modules', m.nav_modules()), on: f.modules },
			{ slug: 'milestones', label: label('milestones', m.nav_milestones()), on: f.milestones },
			{ slug: 'intake', label: label('intake', m.nin_title()), on: f.intake },
			{ slug: 'releases', label: m.nav_releases(), on: true },
			{ slug: 'views', label: label('views', m.nav_views()), on: f.views },
			{ slug: 'pages', label: label('pages', m.nav_pages()), on: f.pages },
			{ slug: 'archive', label: m.nav_archive(), on: true },
			{ slug: 'settings', label: m.pt_settings(), on: true }
		].filter((t) => t.on);
	});
	const base = $derived(`/app/${slug}/projects/${ref}`);
</script>

<div class="flex h-full flex-col">
	<div class="flex h-12 shrink-0 items-center gap-3 border-b px-4 text-sm">
		<span class="grid size-6 shrink-0 place-items-center rounded bg-muted text-xs font-semibold">{project?.icon || ref.slice(0, 1).toUpperCase()}</span>
		<span class="truncate font-medium max-md:hidden">{project?.name ?? ref}</span>
		{#if project}<StarButton {slug} kind="project" id={project.id} />{/if}
		<nav class="flex min-w-0 gap-1 overflow-x-auto md:ml-2" aria-label={m.pt_label()}>
			{#each tabs as t (t.slug)}
				{@const href = `${base}/${t.slug}`}
				{@const active = page.url.pathname.startsWith(href)}
				<a {href} aria-current={active ? 'page' : undefined} class="shrink-0 rounded-md px-3 py-1.5 hover:bg-accent {active ? 'bg-accent font-medium' : 'text-muted-foreground'}">{t.label}</a>
			{/each}
		</nav>
	</div>
	<div class="min-h-0 flex-1">{@render children()}</div>
</div>
