<script lang="ts">
	import { confirmDialog } from '#lib/confirm.svelte';
	import ListSkeleton from '#lib/components/list-skeleton.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { session } from '#lib/session.svelte';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { toast } from 'svelte-sonner';
	import type { components } from '#lib/api/schema';

	type Hook = components['schemas']['Webhook'];
	type Delivery = components['schemas']['WebhookDelivery'];
	const slug = $derived(page.params.ws ?? '');
	const me = $derived(session.workspaces.find((w) => w.slug === slug));
	const canManage = $derived(me?.role === 'owner' || me?.role === 'admin');

	let hooks = $state<Hook[]>([]);
	let events = $state<string[]>([]);
	let loading = $state(true);
	let failed = $state('');
	let url = $state('');
	let chosen = $state<string[]>([]);
	let urlError = $state('');
	let format = $state<'json' | 'slack'>('json');
	let secret = $state('');
	let open = $state('');
	let deliveries = $state<Delivery[]>([]);

	async function load() {
		try {
			const r = await ok(client.GET('/api/v2/workspaces/{ws}/webhooks', { params: { path: { ws: slug } } }));
			hooks = r.items;
			events = r.events;
			failed = '';
		} catch (e) {
			failed = errorText(e, m.wh_error());
		} finally {
			loading = false;
		}
	}
	$effect(() => {
		void slug;
		if (canManage) load();
		else loading = false;
	});
	async function add(e: Event) {
		e.preventDefault();
		urlError = '';
		try {
			const w = await ok(client.POST('/api/v2/workspaces/{ws}/webhooks', { params: { path: { ws: slug } }, body: { url, events: chosen, format } }));
			secret = w.secret ?? '';
			url = '';
			chosen = [];
			await load();
		} catch (err) {
			urlError = errorText(err, m.wh_error_save());
		}
	}
	async function patch(h: Hook, body: components['schemas']['WebhookInput']) {
		try {
			await ok(client.PATCH('/api/v2/workspaces/{ws}/webhooks/{id}', { params: { path: { ws: slug, id: h.id } }, body }));
			await load();
			toast.success(m.wh_saved());
		} catch (err) {
			toast.error(errorText(err, m.wh_error_save()));
		}
	}
	async function loadDeliveries(id: string) {
		try {
			deliveries = (await ok(client.GET('/api/v2/workspaces/{ws}/webhooks/{id}/deliveries', { params: { path: { ws: slug, id } } }))).items;
		} catch {
			deliveries = [];
		}
	}
	function toggle(h: Hook) {
		open = open === h.id ? '' : h.id;
		deliveries = [];
		if (open) loadDeliveries(open);
	}
	async function test(h: Hook) {
		try {
			const d = await ok(client.POST('/api/v2/workspaces/{ws}/webhooks/{id}/test', { params: { path: { ws: slug, id: h.id } } }));
			if (d.ok) toast.success(m.wh_test_ok({ status: d.status_code }));
			else toast.error(m.wh_test_failed({ why: d.error }));
			if (open === h.id) await loadDeliveries(h.id);
		} catch (err) {
			toast.error(errorText(err, m.wh_error_save()));
		}
	}
	async function remove(h: Hook) {
		if (!(await confirmDialog({ title: m.wh_confirm_delete({ url: h.url }), action: m.confirm_delete() }))) return;
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/webhooks/{id}', { params: { path: { ws: slug, id: h.id } } }));
			open = '';
			await load();
			toast.success(m.wh_deleted());
		} catch (err) {
			toast.error(errorText(err, m.wh_error_save()));
		}
	}
	const when = (iso: string) => new Date(iso).toLocaleString(getLocale(), { dateStyle: 'medium', timeStyle: 'medium' });
</script>

<svelte:head><title>{m.wh_title()}</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-3xl space-y-5 px-6 py-8">
		<div>
			<h1 class="text-sm font-medium">{m.wh_title()}</h1>
			<p class="mt-1 text-xs text-muted-foreground">{canManage ? m.wh_hint() : m.set_admin_only()}</p>
		</div>
		{#if canManage}
			<form class="space-y-3 rounded-lg border p-3 text-sm" onsubmit={add} aria-label={m.wh_add()}>
				<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.wh_url()}</span>
					<input class="h-9 rounded-md border bg-background px-3" bind:value={url} placeholder={m.wh_url_placeholder()} maxlength="500" aria-invalid={urlError ? 'true' : undefined} /></label>
				<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.wh_format()}</span>
					<select class="h-9 rounded-md border bg-background px-2" bind:value={format}><option value="json">{m.wh_format_json()}</option><option value="slack">{m.wh_format_slack()}</option></select></label>
				<details>
					<summary class="cursor-pointer text-muted-foreground">{m.wh_events()}: {chosen.length ? chosen.length : m.wh_all_events()}</summary>
					<div class="mt-2 grid gap-1 sm:grid-cols-2">
						{#each events as ev (ev)}<label class="flex items-center gap-2"><input type="checkbox" value={ev} bind:group={chosen} />{ev}</label>{/each}
					</div>
				</details>
				<button class="h-9 rounded-md bg-primary px-3 font-medium text-primary-foreground">{m.wh_add()}</button>
				{#if urlError}<p role="alert" class="text-destructive">{urlError}</p>{/if}
			</form>
			{#if secret}
				<div class="rounded-lg border border-primary/40 bg-primary/5 p-3 text-sm" role="status">
					<p class="font-medium">{m.wh_secret_title()}</p>
					<code class="mt-1 block break-all text-xs" data-testid="wh-secret">{secret}</code>
				</div>
			{/if}

			{#if loading}
				<ListSkeleton />
			{:else if failed}
				<p role="alert" class="text-sm">{failed}</p>
			{:else if hooks.length === 0}
				<p class="rounded-lg border border-dashed p-6 text-center text-sm text-muted-foreground">{m.wh_none()}</p>
			{:else}
				<ul class="space-y-3" data-testid="webhooks">
					{#each hooks as h (h.id)}
						<li class="rounded-lg border bg-card" aria-label={h.url}>
							<div class="flex flex-wrap items-center gap-3 p-3 text-sm">
								<button class="min-w-0 flex-1 truncate text-left font-medium" aria-expanded={open === h.id} onclick={() => toggle(h)}>{h.url}</button>
								<span class="text-xs text-muted-foreground">{h.format === 'slack' ? 'Slack · ' : ''}{h.events.length ? h.events.length : m.wh_all_events()}</span>
								<label class="flex items-center gap-1.5"><input type="checkbox" role="switch" checked={h.active} onchange={(e) => patch(h, { active: e.currentTarget.checked })} aria-label={m.wh_active()} />{m.wh_active()}</label>
								<button class="rounded-md border px-2.5 py-1 hover:bg-foreground/[.04]" onclick={() => test(h)}>{m.wh_test()}</button>
							</div>
							{#if open === h.id}
								<div class="space-y-3 border-t p-3 text-sm">
									<h2 class="font-medium">{m.wh_deliveries()}</h2>
									{#if deliveries.length === 0}
										<p class="text-muted-foreground">{m.wh_no_deliveries()}</p>
									{:else}
										<ul class="divide-y rounded-md border" data-testid="wh-deliveries">
											{#each deliveries as d (d.id)}
												<li class="flex flex-wrap items-baseline gap-x-3 px-3 py-1.5 text-xs">
													<code class="rounded bg-muted px-1.5 py-0.5">{d.event}</code>
													<span class={d.ok ? '' : 'text-destructive'}>{d.ok ? m.wh_ok() : m.wh_failed()}{#if d.status_code} · {d.status_code}{/if}{#if d.error} · {d.error}{/if}</span>
													<span class="ml-auto text-muted-foreground">{when(d.created_at)}</span>
												</li>
											{/each}
										</ul>
									{/if}
									<button class="text-destructive hover:underline" onclick={() => remove(h)}>{m.wh_delete()}</button>
								</div>
							{/if}
						</li>
					{/each}
				</ul>
			{/if}
		{/if}
	</div>
</div>
