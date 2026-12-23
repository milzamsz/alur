<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { client, ok } from '#lib/api';
	import type { components } from '#lib/api/schema';
	import { onLive } from '#lib/live.svelte';
	import { debounced } from '#lib/live.svelte';
	import { workspace } from '#lib/workspace.svelte';
	import CheckIcon from '@lucide/svelte/icons/circle-check';
	import CircleIcon from '@lucide/svelte/icons/circle';
	import { onMount } from 'svelte';
	import { startTour } from './tour';

	type Onboarding = components['schemas']['Onboarding'];
	let { slug }: { slug: string } = $props();

	let state = $state<Onboarding | null>(null);

	// The server counts what exists; this only shows it. It is asked again when something in the workspace changes.
	async function load() {
		try {
			state = await ok(client.GET('/api/v2/workspaces/{ws}/onboarding', { params: { path: { ws: slug } } }));
		} catch {
			state = null; // a checklist is a courtesy: the page works without it
		}
	}
	onMount(load);
	const reload = debounced(load, 500);
	$effect(() =>
		onLive((e) => {
			if (/^(project|work_item)\./.test(e.type) || e.type === 'resync') reload();
		})
	);

	async function dismiss() {
		await ok(client.POST('/api/v2/workspaces/{ws}/onboarding/dismiss', { params: { path: { ws: slug } } }));
		await load();
	}

	const first = $derived(workspace.projects[0]?.identifier);
	const target = (id: string) => {
		const base = '/app/' + slug;
		if (id === 'project') return base + '/projects';
		if (id === 'work_items') return first ? base + '/projects/' + first + '/work-items' : base + '/projects';
		return base + '/settings/members';
	};
	const label = (s: { id: string; have: number; need: number }) =>
		s.id === 'project' ? m.onb_project() : s.id === 'work_items' ? m.onb_work_items({ have: Math.min(s.have, s.need), need: s.need }) : m.onb_colleague();
	const done = $derived(state?.steps.filter((s) => s.done).length ?? 0);
</script>

{#if state?.visible}
	<section class="mb-8 rounded-xl border bg-card p-5" data-tour="onboarding" data-testid="onboarding" aria-labelledby="onboarding-title">
		<div class="flex items-start justify-between gap-4">
			<div>
				<h2 id="onboarding-title" class="font-medium">{m.onb_title()}</h2>
				<p class="mt-0.5 text-sm text-muted-foreground" data-testid="onboarding-progress">{m.onb_progress({ done, total: state.steps.length })}</p>
			</div>
			<div class="flex shrink-0 items-center gap-3">
				<button class="text-xs underline hover:text-foreground" onclick={startTour} data-testid="tour-start">{m.tour_start()}</button>
				<button class="text-xs text-muted-foreground underline hover:text-foreground" onclick={dismiss}>{m.onb_dismiss()}</button>
			</div>
		</div>
		<ul class="mt-4 space-y-2">
			{#each state.steps as s (s.id)}
				<li class="flex items-center gap-3 text-sm" data-testid="onb-step-{s.id}" data-done={s.done}>
					{#if s.done}<CheckIcon class="size-4 text-green-700 dark:text-green-400" aria-hidden="true" />{:else}<CircleIcon class="size-4 text-muted-foreground" aria-hidden="true" />{/if}
					<a class="hover:underline {s.done ? 'text-muted-foreground line-through' : 'font-medium'}" href={target(s.id)}>{label(s)}</a>
					<span class="sr-only">{s.done ? m.onb_step_done() : m.onb_step_todo()}</span>
				</li>
			{/each}
		</ul>
	</section>
{/if}
