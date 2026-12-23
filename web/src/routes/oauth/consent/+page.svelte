<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { errorText } from '#lib/errors';
	import { ApiError, client, ok } from '#lib/api';
	import type { ConsentInfo } from '#lib/types';
	import { loadSession, session } from '#lib/session.svelte';
	import { Button } from '#lib/components/ui/button';
	import { onMount } from 'svelte';

	const q = $derived(page.url.searchParams);
	let info = $state<ConsentInfo | null>(null);
	let workspace = $state('');
	let access = $state<'read' | 'write'>('write');
	let error = $state('');
	let busy = $state(false);

	onMount(async () => {
		// Not signed in yet: remember this page, sign in, and come back to it.
		if (!(await loadSession())) {
			try {
				sessionStorage.setItem('alur_next', page.url.pathname + page.url.search);
			} catch {
				/* the client can start again after sign-in */
			}
			return goto('/auth', { replaceState: true });
		}
		try {
			info = await ok(client.GET('/api/v2/oauth/info', { params: { query: { client_id: q.get('client_id') ?? '', redirect_uri: q.get('redirect_uri') ?? '' } } }));
			workspace = info.workspaces[0]?.slug ?? '';
			if (!(q.get('scope') ?? '').split(' ').includes('write')) access = 'read';
		} catch (e) {
			error = errorText(e, m.consent_error_load());
		}
	});

	async function decide(approve: boolean) {
		busy = true;
		try {
			const r = await ok(
				client.POST('/api/v2/oauth/consent', {
					body: {
						client_id: q.get('client_id') ?? '', redirect_uri: q.get('redirect_uri') ?? '', code_challenge: q.get('code_challenge') ?? undefined,
						scope: access, state: q.get('state') ?? '', workspace, approve
					}
				})
			);
			window.location.href = r.redirect;
		} catch (e) {
			error = errorText(e, m.common_something_wrong());
			busy = false;
		}
	}
</script>

<main class="grid min-h-screen place-items-center bg-muted/30 p-4">
	<div class="w-full max-w-md rounded-xl border bg-card p-8">
		{#if info}
			<h1 class="text-xl font-semibold">{m.consent_heading({ client: info.client_name })}</h1>
			<p class="mt-1 text-sm text-muted-foreground">{m.consent_signed_in({ email: session.me?.email ?? '' })}</p>
			<div class="mt-6 space-y-4 text-sm">
				<label class="block">
					<span class="mb-1 block font-medium">{m.consent_workspace()}</span>
					<select class="h-9 w-full rounded-md border bg-background px-3" bind:value={workspace} aria-label={m.consent_workspace()}>
						{#each info.workspaces as w (w.slug)}<option value={w.slug}>{w.name}</option>{/each}
					</select>
				</label>
				<fieldset class="space-y-2">
					<legend class="mb-1 font-medium">{m.consent_access()}</legend>
					<label class="flex items-start gap-2"><input type="radio" bind:group={access} value="read" /> <span><b>{m.consent_read()}</b><br /><span class="text-muted-foreground">{m.consent_read_desc()}</span></span></label>
					<label class="flex items-start gap-2"><input type="radio" bind:group={access} value="write" /> <span><b>{m.consent_write()}</b><br /><span class="text-muted-foreground">{m.consent_write_desc()}</span></span></label>
				</fieldset>
				<p class="text-muted-foreground">{m.consent_acts()}</p>
			</div>
			{#if error}<p class="mt-4 text-sm text-destructive" role="alert">{error}</p>{/if}
			<div class="mt-6 flex justify-end gap-2">
				<Button variant="outline" disabled={busy} onclick={() => decide(false)}>{m.common_deny()}</Button>
				<Button disabled={busy || !workspace} onclick={() => decide(true)}>{m.consent_allow()}</Button>
			</div>
		{:else if error}
			<p class="text-sm" role="alert">{error}</p>
		{:else}
			<p class="text-sm text-muted-foreground">{m.common_loading()}</p>
		{/if}
	</div>
</main>

<svelte:head>
	<title>{m.title_consent()}</title>
</svelte:head>
