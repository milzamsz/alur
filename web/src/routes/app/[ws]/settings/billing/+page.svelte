<script lang="ts">
	import ListSkeleton from '#lib/components/list-skeleton.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { errorText } from '#lib/errors';
	import { ApiError, client, ok } from '#lib/api';
	import { billing, loadBilling } from '#lib/billing.svelte';
	import { formatDollars, parseDollars } from '#lib/money';
	import { session } from '#lib/session.svelte';
	import { Button } from '#lib/components/ui/button';
	import { Input } from '#lib/components/ui/input';
	import { onMount } from 'svelte';
	import { createForm } from '#lib/forms/form.svelte';
	import FieldError from '#lib/forms/field-error.svelte';
	import { contribution } from '#lib/forms/schemas';
	import { getLocale } from '#lib/paraglide/runtime.js';

	const slug = $derived(page.params.ws ?? '');
	const me = $derived(session.workspaces.find((w) => w.slug === slug));
	const canManage = $derived(me?.role === 'owner' || me?.role === 'admin');
	const st = $derived(billing.status);

	let amount = $state('');
	let months = $state(1);
	let waiting = $state(false);

	const label = { trial: m.billing_state_trial, active: m.billing_state_active, grace: m.billing_state_grace, read_only: m.billing_state_read_only } as const;
	const statusLabel = { pending: m.billing_status_pending, paid: m.billing_status_paid, failed: m.billing_status_failed, refunded: m.billing_status_refunded } as const;
	const money = (cents: number) => formatDollars(cents, getLocale());
	const months_ = (n: number) => (n === 1 ? m.billing_one_month({ count: n }) : m.billing_many_months({ count: n }));

	onMount(async () => {
		await loadBilling(slug);
		if (st && !amount) amount = (st.suggested_cents / 100).toFixed(2);
	});

	const form = createForm({
		schema: () => contribution(st?.minimum_cents ?? 100, money),
		values: () => ({ amount, months }),
		fallback: m.billing_error_start(),
		submit: async (v) => {
			waiting = false;
			const out = await ok(client.POST('/api/v2/workspaces/{ws}/billing/contributions', { params: { path: { ws: slug } }, body: { amount_cents: v.cents, months: v.months } }));
			if (out.url) {
				window.location.href = out.url;
				return;
			}
			waiting = true; // no payment page: an operator confirms the payment by hand
			await loadBilling(slug);
		}
	});
</script>

<div class="h-full overflow-y-auto">
	<div>
		<div class="mx-auto max-w-2xl space-y-8 px-6 py-8">
			{#if st}
				<section data-testid="billing-status">
					<h2 class="mb-1 text-sm font-medium">{m.billing_status()}</h2>
					<p class="text-2xl font-semibold" data-testid="billing-state">{label[st.status]()}</p>
					<dl class="mt-3 grid grid-cols-[10rem_1fr] gap-y-1 text-sm">
						<dt class="text-muted-foreground">{m.billing_trial_ends()}</dt><dd>{st.trial_ends_at}</dd>
						<dt class="text-muted-foreground">{m.billing_paid_until()}</dt><dd>{st.paid_until ?? m.billing_nothing_paid()}</dd>
						<dt class="text-muted-foreground">{m.billing_read_only_from()}</dt><dd>{st.read_only_from}{st.enforced ? '' : m.billing_not_enforced()}</dd>
					</dl>
					{#if st.paid_this_month}<p class="mt-3 text-sm text-muted-foreground">{m.billing_thanks()}</p>{/if}
				</section>

				{#if canManage}
					<section>
						<h2 class="mb-3 text-sm font-medium">{m.billing_contribute()}</h2>
						<p class="mb-3 text-sm text-muted-foreground">{m.billing_intro({ minimum: money(st.minimum_cents), suggested: money(st.suggested_cents) })}</p>
						<form class="flex flex-wrap items-start gap-2" onsubmit={form.submit} novalidate>
							<Input class="w-32" inputmode="decimal" {...form.field('amount')} aria-label={m.billing_amount_label()} placeholder="5.00" bind:value={amount} />
							<select class="h-9 rounded-md border bg-background px-2 text-sm" name="months" aria-label={m.billing_months_label()} bind:value={months}>
								{#each [1, 3, 6, 12] as n (n)}<option value={n}>{months_(n)}</option>{/each}
							</select>
							<Button type="submit" aria-busy={form.busy} disabled={form.busy}>{m.billing_contribute()}</Button>
							<div class="basis-full">
								<FieldError name="amount" error={form.errors.amount} />
								{#if form.formError && !form.errors.amount}<p class="text-sm text-destructive" role="alert">{form.formError}</p>{/if}
							</div>
						</form>
						{#if waiting}<p class="mt-2 text-sm" role="status" data-testid="billing-waiting">{m.billing_waiting()}</p>{/if}
					</section>

					<section>
						<h2 class="mb-3 text-sm font-medium">{m.billing_history()}</h2>
						<ul class="divide-y rounded-lg border" data-testid="billing-history">
							{#each st.history as c (c.id)}
								<li class="flex items-center gap-3 px-4 py-3 text-sm">
									<span class="flex-1">{m.billing_entry({ amount: money(c.amount_cents), months: months_(c.months) })}</span>
									<span class="text-xs text-muted-foreground">{c.created_at.slice(0, 10)}</span>
									<span class="rounded bg-muted px-1.5 text-xs">{statusLabel[c.status]()}</span>
								</li>
							{:else}
								<li class="px-4 py-6 text-center text-sm text-muted-foreground">{m.billing_none()}</li>
							{/each}
						</ul>
					</section>
				{:else}
					<p class="text-sm text-muted-foreground">{m.billing_staff_only()}</p>
				{/if}
			{:else}
				<ListSkeleton />
			{/if}
		</div>
	</div>
</div>

<svelte:head>
	<title>{m.title_billing()}</title>
</svelte:head>
