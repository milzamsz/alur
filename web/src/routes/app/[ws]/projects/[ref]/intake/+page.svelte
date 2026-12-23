<script lang="ts">
	import ListSkeleton from '#lib/components/list-skeleton.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { ApiError, client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { priorities } from '#lib/types';
	import { priorityLabel } from '#lib/priority';
	import { toast } from 'svelte-sonner';
	import { ai, loadAi } from '#lib/ai.svelte';
	import type { components } from '#lib/api/schema';

	type Req = components['schemas']['IntakeRequest'];
	const slug = $derived(page.params.ws ?? '');
	const ref = $derived(page.params.ref ?? '');
	const views = ['pending', 'snoozed', 'closed'] as const;
	const viewLabel = (v: string) => ({ pending: m.nin_view_pending(), snoozed: m.nin_view_snoozed(), closed: m.nin_view_closed() })[v] ?? v;
	const noneLabel = (v: string) => ({ pending: m.nin_none_pending(), snoozed: m.nin_none_snoozed(), closed: m.nin_none_closed() })[v] ?? '';

	let view = $state<(typeof views)[number]>('pending');
	let items = $state<Req[]>([]);
	let loading = $state(true);
	let failed = $state('');
	let open = $state('');
	let title = $state('');
	let details = $state('');
	let who = $state('');
	let email = $state('');
	let titleError = $state('');
	let priority = $state('none');
	let comment = $state('');
	let dup = $state('');
	let until = $state('');
	let decideError = $state('');
	let suggestion = $state<components['schemas']['AiSuggestion'] | null>(null);
	$effect(() => loadAi(slug));
	async function suggest(r: Req) {
		suggestion = null;
		try {
			suggestion = await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/intake/{id}/ai/suggest', { params: { path: { ws: slug, ref, id: r.id } } }));
		} catch (err) {
			decideError = errorText(err, m.ai_error());
		}
	}
	let settings = $state<components['schemas']['IntakeSettings'] | null>(null);

	async function load() {
		try {
			items = (await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/intake', { params: { path: { ws: slug, ref }, query: { view } } }))).items;
			failed = '';
		} catch (e) {
			failed = e instanceof ApiError && e.status === 422 ? m.nin_off() : errorText(e, m.nin_error());
		} finally {
			loading = false;
		}
	}
	$effect(() => {
		void slug;
		void ref;
		void view;
		load();
	});
	$effect(() => {
		ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/intake-settings', { params: { path: { ws: slug, ref } } }))
			.then((s) => (settings = s))
			.catch(() => (settings = null));
	});
	async function setPublic(on: boolean, rotate = false) {
		try {
			settings = await ok(client.PUT('/api/v2/workspaces/{ws}/projects/{ref}/intake-settings', { params: { path: { ws: slug, ref } }, body: { public_enabled: on, rotate } }));
		} catch (err) {
			toast.error(errorText(err, m.nin_error_save()));
		}
	}
	async function add(e: Event) {
		e.preventDefault();
		titleError = '';
		if (!title.trim()) {
			titleError = m.nin_request_title_label();
			return;
		}
		try {
			await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/intake', { params: { path: { ws: slug, ref } }, body: { title, description: details, requester_name: who, requester_email: email } }));
			title = details = who = email = '';
			view = 'pending';
			await load();
		} catch (err) {
			titleError = errorText(err, m.nin_error_save());
		}
	}
	function toggle(r: Req) {
		open = open === r.id ? '' : r.id;
		priority = 'none';
		comment = dup = until = decideError = '';
		suggestion = null;
	}
	async function decide(r: Req, action: string) {
		decideError = '';
		try {
			await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/intake/{id}/decide', { params: { path: { ws: slug, ref, id: r.id } }, body: { action: action as never, priority: action === 'accept' ? (priority as never) : undefined, comment: comment || undefined, duplicate_of: action === 'duplicate' ? dup : undefined, snooze_until: action === 'snooze' && until ? new Date(until).toISOString() : undefined } }));
			open = '';
			await load();
			toast.success(m.nin_decided());
		} catch (err) {
			decideError = errorText(err, m.nin_error_save());
		}
	}
	const formUrl = $derived(settings?.token ? `${location.origin}/intake/${settings.token}` : '');
	const status = (r: Req) => (r.status === 'accepted' ? m.nin_status_accepted({ item: r.work_item ?? '' }) : r.status === 'duplicate' ? m.nin_status_duplicate({ item: r.work_item ?? '' }) : r.status === 'declined' ? m.nin_status_declined() : r.snoozed_until ? m.nin_status_snoozed({ date: new Date(r.snoozed_until).toLocaleDateString() }) : '');
</script>

<svelte:head><title>{m.nin_title()}</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-4xl space-y-5 p-6">
		{#if failed}
			<p role="alert" class="text-sm">{failed}</p>
		{:else}
			<form class="space-y-3 rounded-lg border p-3 text-sm" onsubmit={add} aria-label={m.nin_add()}>
				<div class="flex flex-wrap gap-3">
					<label class="flex min-w-56 flex-1 flex-col gap-1"><span class="text-muted-foreground">{m.nin_request_title_label()}</span><input class="h-9 rounded-md border bg-background px-3" bind:value={title} maxlength="200" aria-invalid={titleError ? 'true' : undefined} /></label>
					<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.nin_requester()}</span><input class="h-9 rounded-md border bg-background px-3" bind:value={who} maxlength="120" /></label>
					<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.nin_email()}</span><input class="h-9 rounded-md border bg-background px-3" bind:value={email} maxlength="254" /></label>
				</div>
				<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.nin_description()}</span><textarea class="min-h-16 rounded-md border bg-background p-2" bind:value={details} maxlength="5000"></textarea></label>
				<button class="h-9 rounded-md bg-primary px-3 font-medium text-primary-foreground">{m.nin_submit()}</button>
				{#if titleError}<p role="alert" class="text-destructive">{titleError}</p>{/if}
			</form>

			<div class="flex gap-1 text-sm" role="tablist" aria-label={m.nin_title()}>
				{#each views as v}<button role="tab" aria-selected={view === v} class="rounded-md px-3 py-1.5 {view === v ? 'bg-accent font-medium' : 'text-muted-foreground hover:bg-accent'}" onclick={() => (view = v)}>{viewLabel(v)}</button>{/each}
			</div>

			{#if loading}
				<ListSkeleton />
			{:else if items.length === 0}
				<p class="rounded-lg border border-dashed p-6 text-center text-sm text-muted-foreground">{noneLabel(view)}</p>
			{:else}
				<ul class="space-y-2" data-testid="intake">
					{#each items as r (r.id)}
						<li class="rounded-lg border bg-card" aria-label={r.title}>
							<div class="flex flex-wrap items-center gap-3 p-3 text-sm">
								<div class="min-w-0 flex-1">
									<p class="truncate font-medium">{r.title}</p>
									<p class="text-xs text-muted-foreground">{[r.requester_name || r.requester_email, r.source === 'form' ? m.nin_via_form() : '', status(r)].filter(Boolean).join(' · ')}</p>
								</div>
								{#if r.status === 'pending'}<button class="rounded-md border px-2.5 py-1 hover:bg-foreground/[.04]" aria-expanded={open === r.id} onclick={() => toggle(r)}>{m.nin_open()}</button>{/if}
							</div>
							{#if open === r.id}
								<div class="space-y-3 border-t p-3 text-sm">
									{#if r.description}<p class="whitespace-pre-wrap">{r.description}</p>{/if}
									<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.nin_comment()}</span><input class="h-9 rounded-md border bg-background px-3" bind:value={comment} maxlength="5000" /></label>
									<div class="flex flex-wrap items-end gap-2">
										<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.nin_priority()}</span><select class="h-9 rounded-md border bg-background px-2" bind:value={priority}>{#each priorities as p}<option value={p}>{priorityLabel[p as keyof typeof priorityLabel]}</option>{/each}</select></label>
										<button class="h-9 rounded-md bg-primary px-3 font-medium text-primary-foreground" onclick={() => decide(r, 'accept')}>{m.nin_accept()}</button>
										<button class="h-9 rounded-md border px-3 hover:bg-foreground/[.04]" onclick={() => decide(r, 'decline')}>{m.nin_decline()}</button>
									</div>
									<div class="flex flex-wrap items-end gap-2">
										<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.nin_dup_of()}</span><input class="h-9 w-32 rounded-md border bg-background px-3" bind:value={dup} placeholder="ALUR-12" /></label>
										<button class="h-9 rounded-md border px-3 hover:bg-foreground/[.04]" onclick={() => decide(r, 'duplicate')}>{m.nin_duplicate()}</button>
										<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.nin_snooze()}</span><input type="datetime-local" class="h-9 rounded-md border bg-background px-2" bind:value={until} /></label>
										<button class="h-9 rounded-md border px-3 hover:bg-foreground/[.04]" disabled={!until} onclick={() => decide(r, 'snooze')}>{m.nin_snooze()}</button>
									</div>
									{#if ai.enabled}
										<div class="space-y-1" data-testid="intake-ai">
											<button class="rounded-md border px-2.5 py-1 hover:bg-foreground/[.04]" onclick={() => suggest(r)}>{m.ai_suggest()}</button>
											{#if suggestion}
												<p>{m.ai_suggestion({ priority: suggestion.priority })} <button class="underline" onclick={() => (priority = suggestion!.priority)}>{m.ai_use_priority()}</button></p>
												{#if suggestion.reason}<p class="text-xs text-muted-foreground">{suggestion.reason}</p>{/if}
												{#each suggestion.duplicates as d (d.id)}<p>{m.ai_duplicate_of({ item: d.identifier })} <button class="underline" onclick={() => (dup = d.identifier)}>{m.nin_duplicate()}</button></p>{/each}
											{/if}
										</div>
									{/if}
									{#if decideError}<p role="alert" class="text-destructive">{decideError}</p>{/if}
								</div>
							{/if}
							{#if r.status === 'pending' && r.snoozed_until && open !== r.id}
								<div class="border-t px-3 py-2"><button class="text-sm text-muted-foreground hover:underline" onclick={() => decide(r, 'unsnooze')}>{m.nin_unsnooze()}</button></div>
							{/if}
						</li>
					{/each}
				</ul>
			{/if}

			{#if settings}
				<section class="space-y-2 rounded-lg border p-3 text-sm" data-testid="intake-public">
					<h2 class="font-medium">{m.nin_public()}</h2>
					<p class="text-xs text-muted-foreground">{m.nin_public_hint()}</p>
					<label class="flex items-center gap-2"><input type="checkbox" role="switch" checked={settings.public_enabled} onchange={(e) => setPublic(e.currentTarget.checked)} />{m.nin_public_on()}</label>
					{#if settings.public_enabled && formUrl}
						<p class="text-muted-foreground">{m.nin_public_address()}</p>
						<code class="block break-all rounded bg-muted px-2 py-1 text-xs" data-testid="intake-url">{formUrl}</code>
						<button class="text-muted-foreground hover:underline" onclick={() => setPublic(true, true)}>{m.nin_rotate()}</button> <span class="text-xs text-muted-foreground">{m.nin_rotate_hint()}</span>
					{/if}
				</section>
			{/if}
		{/if}
	</div>
</div>
