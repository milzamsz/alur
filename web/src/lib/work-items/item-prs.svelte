<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { client, ok } from '#lib/api';
	import type { components } from '#lib/api/schema';

	type PR = components['schemas']['GithubPullRequest'];
	let { slug, ref, seq }: { slug: string; ref: string; seq: number } = $props();
	let items = $state<PR[]>([]);
	const stateLabel = (s: string) => ({ open: m.gh_pr_open(), closed: m.gh_pr_closed(), merged: m.gh_pr_merged() })[s] ?? s;

	$effect(() => {
		ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/pull-requests', { params: { path: { ws: slug, ref, seq } } }))
			.then((r) => (items = r.items))
			.catch(() => (items = []));
	});
</script>

{#if items.length > 0}
	<section class="space-y-1.5 border-t px-4 py-3" data-testid="item-prs" aria-label={m.gh_prs()}>
		<h3 class="text-xs font-medium text-muted-foreground">{m.gh_prs()}</h3>
		<ul class="space-y-1 text-sm">
			{#each items as p (p.repository + p.number)}
				<li class="flex items-baseline gap-2">
					<span class="shrink-0 rounded border px-1.5 text-xs {p.state === 'merged' ? 'border-violet-500/50' : p.state === 'open' ? 'border-green-600/50' : ''}">{stateLabel(p.state)}</span>
					<a class="min-w-0 truncate underline-offset-2 hover:underline" href={p.url} target="_blank" rel="noopener noreferrer">{p.repository}#{p.number} {p.title}</a>
				</li>
			{/each}
		</ul>
	</section>
{/if}
