<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { confirmDialog } from '#lib/confirm.svelte';
	import { goto } from '$app/navigation';
	import { ApiError, client, ok } from '#lib/api';
	import { formatDollars, parseDollars } from '#lib/money';
	import { loadSession, session } from '#lib/session.svelte';
	import { Button } from '#lib/components/ui/button';
	import { Input } from '#lib/components/ui/input';
	import type { components } from '#lib/api/schema';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { createForm } from '#lib/forms/form.svelte';
	import FieldError from '#lib/forms/field-error.svelte';
	import { costs } from '#lib/forms/schemas';

	type Period = components['schemas']['FundingPeriod'];
	type Pending = components['schemas']['PendingContribution'];
	type Adoption = components['schemas']['Adoption'];

	let period = $state<Period | null>(null);
	let pending = $state<Pending[]>([]);
	let allowed = $state<boolean | null>(null);
	let adoption = $state<Adoption | null>(null);
	let infra = $state('');
	let people = $state('');
	let support = $state('');

	async function load() {
		period = await ok(client.GET('/api/v2/operator/funding'));
		pending = (await ok(client.GET('/api/v2/operator/contributions/pending'))).items;
		adoption = await ok(client.GET('/api/v2/operator/adoption')).catch(() => null); // the funding page works without it
		infra = (period.cost_infra_cents / 100).toFixed(2);
		people = (period.cost_people_cents / 100).toFixed(2);
		support = (period.cost_support_cents / 100).toFixed(2);
	}

	onMount(async () => {
		if (!session.loaded && !(await loadSession())) return goto('/auth', { replaceState: true });
		try {
			await load();
			allowed = true;
		} catch {
			allowed = false; // to anyone who is not an operator the page does not exist
		}
	});

	const costForm = createForm({
		schema: costs,
		values: () => ({ infra, people, support }),
		fallback: 'Could not save the costs',
		submit: async (v) => {
			period = await ok(client.PUT('/api/v2/operator/funding/costs', { body: { infra_cents: v.infra, people_cents: v.people, support_cents: v.support } }));
			toast.success('Costs saved');
		}
	});

	async function settle(c: Pending, paid: boolean) {
		const what = (paid ? 'Confirm payment of ' : 'Mark as failed: ') + formatDollars(c.amount_cents) + ' from ' + c.workspace_name + '?';
		if (!(await confirmDialog({ title: what, action: m.confirm_ok() }))) return;
		try {
			await ok(client.POST('/api/v2/operator/contributions/{id}/settle', { params: { path: { id: c.id } }, body: { paid } }));
			await load();
		} catch (err) {
			toast.error(err instanceof ApiError ? err.message : 'Could not settle the contribution');
		}
	}
</script>

{#if allowed === null}
	<p class="p-8 text-sm text-muted-foreground">Loading…</p>
{:else if !allowed}
	<p class="p-8 text-sm" role="alert">This page does not exist.</p>
{:else if period}
	<div class="mx-auto max-w-3xl space-y-8 px-6 py-8">
		<h1 class="text-lg font-semibold">Funding, {period.month}</h1>
		<section>
			<dl class="grid grid-cols-[12rem_1fr] gap-y-1 text-sm" data-testid="operator-period">
				<dt class="text-muted-foreground">Target</dt><dd>{formatDollars(period.target_cents)}</dd>
				<dt class="text-muted-foreground">Collected</dt><dd>{formatDollars(period.collected_cents)} from {period.contributors} workspaces</dd>
				<dt class="text-muted-foreground">Carried in</dt><dd>{formatDollars(period.carry_in_cents)} (missed in a row: {period.missed_streak})</dd>
				<dt class="text-muted-foreground">Cost share, company share</dt><dd>{formatDollars(period.cost_share_cents)}, {formatDollars(period.company_share_cents)}</dd>
				<dt class="text-muted-foreground">Days left</dt><dd>{period.days_left}</dd>
			</dl>
		</section>
		<section>
			<h2 class="mb-3 text-sm font-medium">Operating costs this month</h2>
			<form class="flex flex-wrap items-end gap-2" onsubmit={costForm.submit} novalidate>
				<label class="text-xs text-muted-foreground">Infrastructure<Input class="mt-1 w-32 text-sm text-foreground" inputmode="decimal" {...costForm.field('infra')} bind:value={infra} /></label>
				<label class="text-xs text-muted-foreground">People<Input class="mt-1 w-32 text-sm text-foreground" inputmode="decimal" {...costForm.field('people')} bind:value={people} /></label>
				<label class="text-xs text-muted-foreground">Support<Input class="mt-1 w-32 text-sm text-foreground" inputmode="decimal" {...costForm.field('support')} bind:value={support} /></label>
				<Button type="submit" aria-busy={costForm.busy} disabled={costForm.busy}>Save costs</Button>
			</form>
			<FieldError name="infra" error={costForm.errors.infra} />
			<FieldError name="people" error={costForm.errors.people} />
			<FieldError name="support" error={costForm.errors.support} />
			{#if costForm.formError && Object.keys(costForm.errors).length === 0}<p class="mt-2 text-sm text-destructive" role="alert">{costForm.formError}</p>{/if}
		</section>
		<section>
			<h2 class="mb-3 text-sm font-medium">Waiting for payment <span class="text-muted-foreground">{pending.length}</span></h2>
			<ul class="divide-y rounded-lg border" data-testid="operator-pending">
				{#each pending as c (c.id)}
					<li class="flex items-center gap-3 px-4 py-3 text-sm">
						<span class="min-w-0 flex-1 truncate">{c.workspace_name} <span class="text-muted-foreground">({c.workspace_slug})</span></span>
						<span>{formatDollars(c.amount_cents)} for {c.months} {c.months === 1 ? 'month' : 'months'}</span>
						<span class="text-xs text-muted-foreground">{c.provider}</span>
						<Button size="sm" onclick={() => settle(c, true)}>Confirm payment</Button>
						<button class="text-xs text-muted-foreground hover:text-destructive" onclick={() => settle(c, false)}>Fail</button>
					</li>
				{:else}
					<li class="px-4 py-6 text-center text-sm text-muted-foreground">Nothing is waiting.</li>
				{/each}
			</ul>
		</section>
		{#if adoption}
			<section>
				<h2 class="mb-3 text-sm font-medium">How far workspaces get</h2>
				<dl class="grid grid-cols-[12rem_1fr] gap-y-1 text-sm" data-testid="operator-adoption">
					<dt class="text-muted-foreground">Workspaces</dt><dd>{adoption.workspaces} ({adoption.new_last_30_days} new in 30 days)</dd>
					<dt class="text-muted-foreground">With a project</dt><dd>{adoption.with_project}</dd>
					<dt class="text-muted-foreground">With five work items</dt><dd>{adoption.with_five_work_items}</dd>
					<dt class="text-muted-foreground">With a page</dt><dd>{adoption.with_page}</dd>
					<dt class="text-muted-foreground">With a colleague</dt><dd>{adoption.with_colleague}</dd>
					<dt class="text-muted-foreground">Activated</dt><dd>{adoption.activated}</dd>
					<dt class="text-muted-foreground">Hours to activate</dt><dd>{adoption.activated ? `median ${adoption.median_hours_to_activation.toFixed(1)}, slowest tenth ${adoption.p90_hours_to_activation.toFixed(1)}` : 'no workspace has activated yet'}</dd>
				</dl>
				{#if adoption.cohorts.length}
					<table class="mt-4 w-full text-sm" data-testid="operator-cohorts">
						<caption class="mb-1 text-left text-xs text-muted-foreground">By the month the workspace was created. Months with fewer than 5 workspaces are not shown.</caption>
						<thead><tr class="text-left text-xs text-muted-foreground"><th class="py-1 font-normal">Month</th><th class="font-normal">Workspaces</th><th class="font-normal">Activated</th></tr></thead>
						<tbody>
							{#each adoption.cohorts as c (c.month)}
								<tr class="border-t"><td class="py-1">{c.month}</td><td>{c.workspaces}</td><td>{c.activated} ({Math.round((100 * c.activated) / c.workspaces)}%)</td></tr>
							{/each}
						</tbody>
					</table>
				{/if}
			</section>
		{/if}
	</div>
{/if}

<svelte:head>
	<title>Funding and adoption · Alur</title>
</svelte:head>
