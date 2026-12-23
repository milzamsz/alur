<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { session } from '#lib/session.svelte';
	import WorkspaceMark from '#lib/shell/workspace-mark.svelte';
	import { Input } from '#lib/components/ui/input';

	let query = $state('');
	const workspace = $derived(session.workspaces.find((w) => w.slug === slug));

	let { children } = $props();
	const slug = $derived(page.params.ws ?? '');
	const groups = $derived([
		{ label: m.nav_workspace(), links: [
			['general', m.set_general()], ['members', m.nav_members()], ['billing', m.nav_contribution()]
		] },
		{ label: m.set_group_work(), links: [['templates', m.tp_title()], ['rules', m.set_rules()]] },
		{ label: m.set_group_wiki(), links: [['wiki-labels', m.wl_title()]] },
		{ label: m.set_group_ai(), links: [['assistant', m.set_assistant()], ['agents', m.set_agents()], ['assistant?section=memory', m.as_memories()]] },
		{ label: m.set_group_admin(), links: [
			['integrations', m.set_integrations()], ['webhooks', m.set_webhooks()], ['audit', m.set_audit()]
		] }
	]);
	const filtered = $derived(groups.map((group) => ({
		...group,
		links: group.links.filter(([, label]) =>
			label.toLocaleLowerCase().includes(query.trim().toLocaleLowerCase()))
	})).filter((group) => group.links.length));
</script>

<div class="flex h-full min-h-0 flex-col md:flex-row">
	<nav class="max-h-56 shrink-0 overflow-y-auto border-b bg-muted/25 p-4 md:max-h-none md:w-60 md:border-e md:border-b-0" aria-label={m.set_nav_label()}>
		<h2 class="font-semibold">{m.set_nav_label()}</h2>
		{#if workspace}
			<div class="mt-3 flex items-center gap-2">
				<WorkspaceMark name={workspace.name} emoji={workspace.logo_emoji} color={workspace.logo_color} />
				<span class="truncate text-sm text-muted-foreground">{workspace.name}</span>
			</div>
		{/if}
		<div class="my-4">
			<Input type="search" bind:value={query} placeholder={m.set_search()} aria-label={m.set_search()} />
		</div>
		{#each filtered as group (group.label)}
			<div class="mb-3 border-b pb-3 last:border-b-0">
				<h3 class="mb-1 px-2 text-xs font-medium text-muted-foreground">{group.label}</h3>
				{#each group.links as [id, label] (id)}
					{@const href = `/app/${slug}/settings/${id}`}
					{@const here = (page.url.pathname + page.url.search) === href}
					<a {href} aria-current={here ? 'page' : undefined} class="block rounded-md px-2 py-1.5 text-sm hover:bg-accent {here ? 'bg-accent font-medium' : ''}">{label}</a>
				{/each}
			</div>
		{:else}
			<p class="text-sm text-muted-foreground" role="status">{m.set_no_results()}</p>
		{/each}
	</nav>
	<div class="min-h-0 min-w-0 flex-1 overflow-y-auto">{@render children()}</div>
</div>
