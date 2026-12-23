<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { errorText } from '#lib/errors';
	import { ApiError, client, ok } from '#lib/api';
	import { loadSession, session } from '#lib/session.svelte';
	import { Button } from '#lib/components/ui/button';
	import type { Approval } from '#lib/types';
	import { onMount } from 'svelte';
	import { getLocale } from '#lib/paraglide/runtime.js';

	const highlight = $derived(page.url.searchParams.get('id') ?? '');
	let items = $state<Approval[]>([]);
	let loaded = $state(false);
	let error = $state('');
	let busy = $state('');

	async function load() {
		try {
			items = (await ok(client.GET('/api/v2/approvals'))).items;
			error = '';
		} catch (e) {
			error = errorText(e, m.appr_error_load());
		}
		loaded = true;
	}

	onMount(async () => {
		// Not signed in: remember this page, sign in, and come back to it.
		if (!(await loadSession())) {
			try {
				sessionStorage.setItem('alur_next', page.url.pathname + page.url.search);
			} catch {
				/* the person can open the link again after signing in */
			}
			return goto('/auth', { replaceState: true });
		}
		await load();
	});

	async function decide(a: Approval, approve: boolean) {
		busy = a.id;
		try {
			const params = { params: { path: { id: a.id } } };
			await ok(approve ? client.POST('/api/v2/approvals/{id}/approve', params) : client.POST('/api/v2/approvals/{id}/deny', params));
			await load();
		} catch (e) {
			error = e instanceof ApiError && e.status === 404 ? m.appr_gone() : m.common_something_wrong();
			await load();
		} finally {
			busy = '';
		}
	}

	const when = (iso: string) => new Date(iso).toLocaleTimeString(getLocale(), { hour: '2-digit', minute: '2-digit' });
</script>

<main class="mx-auto min-h-screen max-w-2xl p-4 py-10">
	<h1 class="text-xl font-semibold">{m.appr_heading()}</h1>
	<p class="mt-1 text-sm text-muted-foreground">
		{m.appr_intro_1({ email: session.me?.email ?? m.common_you() })}
		<b>{m.appr_intro_bold()}</b>{m.appr_intro_2()}
	</p>

	{#if error}<p class="mt-4 text-sm text-destructive" role="alert">{error}</p>{/if}

	{#if !loaded}
		<p class="mt-6 text-sm text-muted-foreground">{m.common_loading()}</p>
	{:else if items.length === 0}
		<p class="mt-6 rounded-xl border bg-card p-6 text-sm text-muted-foreground" data-testid="approvals-empty">{m.appr_empty()}</p>
	{:else}
		<ul class="mt-6 space-y-4">
			{#each items as a (a.id)}
				<li class="rounded-xl border bg-card p-5 {a.id === highlight ? 'ring-2 ring-primary' : ''}" data-testid="approval">
					<p class="text-xs text-muted-foreground">{m.appr_meta({ workspace: a.workspace.name, asked: a.token_name ? m.appr_asked_token({ name: a.token_name }) : m.appr_asked_app(), time: when(a.expires_at) })}</p>
					<p class="mt-2 font-medium" data-testid="approval-summary">{a.summary}</p>
					<details class="mt-2 text-sm">
						<summary class="cursor-pointer text-muted-foreground">{m.appr_exact({ tool: a.tool })}</summary>
						<pre class="mt-2 overflow-x-auto rounded-md bg-muted p-3 text-xs">{JSON.stringify(a.args, null, 2)}</pre>
					</details>
					<div class="mt-4 flex justify-end gap-2">
						<Button variant="outline" disabled={busy === a.id} onclick={() => decide(a, false)}>{m.common_deny()}</Button>
						<Button disabled={busy === a.id} onclick={() => decide(a, true)}>{m.appr_approve()}</Button>
					</div>
				</li>
			{/each}
		</ul>
	{/if}
</main>

<svelte:head>
	<title>{m.title_approvals()}</title>
</svelte:head>
