<script lang="ts">
	import { confirmDialog } from '#lib/confirm.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { session } from '#lib/session.svelte';
	import { toast } from 'svelte-sonner';
	import AgentForm from '#lib/ai/agent-form.svelte';
	import type { components } from '#lib/api/schema';

	type Run = components['schemas']['AiAgentRun'];
	const slug = $derived(page.params.ws ?? '');
	const id = $derived(page.params.id ?? '');
	const staff = $derived(['owner', 'admin'].includes(session.workspaces.find((w) => w.slug === slug)?.role ?? ''));
	let agent = $state<components['schemas']['AiAgent'] | null>(null);
	let runs = $state<Run[]>([]);
	let busy = $state(false);

	async function load() {
		try {
			const list = await ok(client.GET('/api/v2/workspaces/{ws}/ai/agents', { params: { path: { ws: slug } } }));
			agent = list.items.find((g) => g.id === id) ?? null;
			runs = (await ok(client.GET('/api/v2/workspaces/{ws}/ai/agents/{id}/runs', { params: { path: { ws: slug, id } } }))).items;
		} catch {
			runs = [];
		}
	}
	$effect(() => {
		if (staff) load();
	});
	async function runNow() {
		busy = true;
		try {
			await ok(client.POST('/api/v2/workspaces/{ws}/ai/agents/{id}/run', { params: { path: { ws: slug, id } } }));
			await load();
		} catch (err) {
			toast.error(errorText(err, m.ag_error()));
		} finally {
			busy = false;
		}
	}
	async function remove() {
		if (!agent || !(await confirmDialog({ title: m.ag_confirm_delete({ name: agent.name }), action: m.confirm_delete() }))) return;
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/ai/agents/{id}', { params: { path: { ws: slug, id } } }));
			goto(`/app/${slug}/ask/agents`);
		} catch (err) {
			toast.error(errorText(err, m.ag_error()));
		}
	}
	const via = (t: string) => ({ mention: m.ag_run_via_mention(), item_created: m.ag_run_via_item_created(), schedule: m.ag_run_via_schedule(), manual: m.ag_run_via_manual() })[t] ?? t;
	const when = (iso: string) => new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }).format(new Date(iso));
	const itemHref = (label: string) => `/app/${slug}/projects/${label.split('-')[0]}/work-items?peek=${label.split('-')[1]}`;
</script>

<svelte:head><title>{agent?.name ?? m.ag_title()}</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-2xl space-y-8 p-6">
		{#if !staff}
			<p class="text-sm text-muted-foreground">{m.ag_admins_only()}</p>
		{:else if agent}
			<div><h1 class="mb-4 text-lg font-semibold">{m.ag_form_edit()}</h1>{#key agent.id}<AgentForm {slug} {agent} />{/key}</div>
			<section class="space-y-3" data-testid="agent-runs">
				<div class="flex items-center gap-2">
					<div class="min-w-0 flex-1"><h2 class="text-sm font-medium">{m.ag_runs()}</h2><p class="text-xs text-muted-foreground">{m.ag_runs_hint()}</p></div>
					<button class="h-9 rounded-md border px-3 text-sm hover:bg-foreground/[.04] disabled:opacity-60" disabled={busy} onclick={runNow}>{busy ? m.ag_running() : m.ag_run_now()}</button>
				</div>
				{#if runs.length === 0}<p class="text-sm text-muted-foreground">{m.ag_no_runs()}</p>{:else}
					<ul class="space-y-2">
						{#each runs as r (r.id)}
							<li class="rounded-lg border p-3 text-sm" data-testid="agent-run">
								<div class="mb-1 flex flex-wrap items-center gap-2 text-xs text-muted-foreground"><span class="rounded border px-1.5">{via(r.trigger)}</span>{#if r.subject_label}<a class="underline-offset-2 hover:underline" href={itemHref(r.subject_label)}>{r.subject_label}</a>{/if}<span class="ml-auto">{when(r.created_at)}</span></div>
								{#if r.error}<p class="text-destructive">{m.ag_run_failed({ error: r.error })}</p>{:else}<p class="whitespace-pre-wrap">{r.output}</p>{/if}
							</li>
						{/each}
					</ul>
				{/if}
			</section>
			<div class="border-t pt-4"><button class="text-sm text-destructive hover:underline" onclick={remove}>{m.ag_delete()}</button></div>
		{/if}
	</div>
</div>
