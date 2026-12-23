<script lang="ts">
	import ListSkeleton from '#lib/components/list-skeleton.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { toast } from 'svelte-sonner';
	import type { components } from '#lib/api/schema';

	type Customer = components['schemas']['Customer'];
	type Req = components['schemas']['CustomerRequest'];
	const slug = $derived(page.params.ws ?? '');

	let customers = $state<Customer[]>([]);
	let requests = $state<Req[]>([]);
	let loading = $state(true);
	let failed = $state('');
	let filter = $state('');
	let important = $state(false);
	let name = $state('');
	let domain = $state('');
	let nameError = $state('');
	let who = $state('');
	let item = $state('');
	let body = $state('');
	let mark = $state(false);
	let reqError = $state('');

	async function load() {
		try {
			const query = { ...(filter ? { customer_id: filter } : {}), ...(important ? { important: true } : {}) };
			const [c, r] = await Promise.all([ok(client.GET('/api/v2/workspaces/{ws}/customers', { params: { path: { ws: slug } } })), ok(client.GET('/api/v2/workspaces/{ws}/customer-requests', { params: { path: { ws: slug }, query } }))]);
			customers = c.items;
			requests = r.items;
			failed = '';
		} catch (e) {
			failed = errorText(e, m.crm_error());
		} finally {
			loading = false;
		}
	}
	$effect(() => {
		void slug;
		void filter;
		void important;
		load();
	});
	async function addCustomer(e: Event) {
		e.preventDefault();
		nameError = '';
		if (!name.trim()) {
			nameError = m.crm_name();
			return;
		}
		try {
			await ok(client.POST('/api/v2/workspaces/{ws}/customers', { params: { path: { ws: slug } }, body: { name, domain } }));
			name = domain = '';
			await load();
		} catch (err) {
			nameError = errorText(err, m.crm_error_save());
		}
	}
	async function record(e: Event) {
		e.preventDefault();
		reqError = '';
		if (!who) {
			reqError = m.crm_pick_customer();
			return;
		}
		try {
			await ok(client.POST('/api/v2/workspaces/{ws}/customer-requests', { params: { path: { ws: slug } }, body: { customer_id: who, work_item: item, body, important: mark } }));
			item = body = '';
			mark = false;
			await load();
			toast.success(m.crm_saved());
		} catch (err) {
			reqError = errorText(err, m.crm_error_save());
		}
	}
</script>

<svelte:head><title>{m.crm_title()}</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-4xl space-y-6 p-6">
		<h1 class="text-lg font-semibold">{m.crm_title()}</h1>

		<form class="flex flex-wrap items-end gap-3 rounded-lg border p-3 text-sm" onsubmit={addCustomer} aria-label={m.crm_add()}>
			<label class="flex min-w-44 flex-1 flex-col gap-1"><span class="text-muted-foreground">{m.crm_name()}</span><input class="h-9 rounded-md border bg-background px-3" bind:value={name} maxlength="120" aria-invalid={nameError ? 'true' : undefined} /></label>
			<label class="flex min-w-44 flex-1 flex-col gap-1"><span class="text-muted-foreground">{m.crm_domain()}</span><input class="h-9 rounded-md border bg-background px-3" bind:value={domain} maxlength="253" /></label>
			<button class="h-9 rounded-md bg-primary px-3 font-medium text-primary-foreground">{m.crm_add()}</button>
			{#if nameError}<p role="alert" class="w-full text-destructive">{nameError}</p>{/if}
		</form>

		{#if loading}
			<ListSkeleton />
		{:else if failed}
			<p role="alert" class="text-sm">{failed}</p>
		{:else if customers.length === 0}
			<div class="rounded-lg border border-dashed p-8 text-center">
				<p class="font-medium">{m.crm_none()}</p>
				<p class="mt-1 text-sm text-muted-foreground">{m.crm_none_hint()}</p>
			</div>
		{:else}
			<form class="space-y-3 rounded-lg border p-3 text-sm" onsubmit={record} aria-label={m.crm_request_new()}>
				<div class="flex flex-wrap gap-3">
					<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.crm_customer()}</span>
						<select class="h-9 rounded-md border bg-background px-2" bind:value={who}><option value="">{m.crm_pick_customer()}</option>{#each customers as c (c.id)}<option value={c.id}>{c.name}</option>{/each}</select></label>
					<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.crm_work_item()}</span><input class="h-9 w-40 rounded-md border bg-background px-3" bind:value={item} placeholder={m.crm_work_item_placeholder()} /></label>
					<label class="flex h-9 items-center gap-2 self-end"><input type="checkbox" bind:checked={mark} />{m.crm_important()}</label>
				</div>
				<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.crm_body()}</span><textarea class="min-h-16 rounded-md border bg-background p-2" bind:value={body} maxlength="20000"></textarea></label>
				<button class="h-9 rounded-md border px-3 font-medium hover:bg-foreground/[.04]">{m.crm_record()}</button>
				{#if reqError}<p role="alert" class="text-destructive">{reqError}</p>{/if}
			</form>

			<section class="space-y-3">
				<div class="flex flex-wrap items-center gap-3 text-sm">
					<h2 class="font-medium">{m.crm_requests()}</h2>
					<select class="h-8 rounded-md border bg-background px-2" bind:value={filter} aria-label={m.crm_customer()}><option value="">{m.crm_all()}</option>{#each customers as c (c.id)}<option value={c.id}>{c.name}</option>{/each}</select>
					<label class="flex items-center gap-1.5"><input type="checkbox" bind:checked={important} />{m.crm_only_important()}</label>
				</div>
				{#if requests.length === 0}
					<p class="text-sm text-muted-foreground">{m.crm_no_requests()}</p>
				{:else}
					<ul class="divide-y rounded-lg border" data-testid="requests">
						{#each requests as r (r.id)}
							<li class="space-y-1 px-4 py-3 text-sm">
								<p class="text-xs text-muted-foreground">{r.customer.name}{#if r.work_item} · {r.work_item}{/if}{#if r.module} · {r.module.name}{/if}{#if r.important} · {m.crm_important()}{/if}</p>
								{#if r.body}<p class="whitespace-pre-wrap">{r.body}</p>{/if}
							</li>
						{/each}
					</ul>
				{/if}
			</section>
		{/if}
	</div>
</div>
