<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { onMount } from 'svelte';

	// A page anyone may open: it needs no account. It talks to the public intake routes only.
	const token = $derived(page.params.token ?? '');
	let form = $state<{ project: string; workspace: string } | null>(null);
	let missing = $state(false);
	let sent = $state(false);
	let title = $state('');
	let details = $state('');
	let name = $state('');
	let email = $state('');
	let website = $state('');
	let error = $state('');
	let busy = $state(false);

	onMount(async () => {
		try {
			const r = await fetch(`/api/v2/public/intake/${encodeURIComponent(token)}`);
			if (!r.ok) throw new Error('missing');
			form = await r.json();
		} catch {
			missing = true;
		}
	});
	async function send(e: Event) {
		e.preventDefault();
		error = '';
		if (!title.trim() || busy) {
			error = m.pub_what();
			return;
		}
		busy = true;
		try {
			const r = await fetch(`/api/v2/public/intake/${encodeURIComponent(token)}`, { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ title, description: details, requester_name: name, requester_email: email, website }) });
			if (!r.ok) {
				const j = await r.json().catch(() => ({}));
				error = Object.values((j?.error?.fields ?? {}) as Record<string, string>)[0] ?? m.pub_error();
				return;
			}
			sent = true;
			title = details = '';
		} catch {
			error = m.pub_error();
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>{m.pub_title()}</title></svelte:head>

<main class="mx-auto max-w-lg space-y-5 p-6 pt-16">
	{#if missing}
		<p class="text-sm" role="alert">{m.pub_missing()}</p>
	{:else if form}
		<div>
			<h1 class="text-xl font-semibold">{m.pub_title()}</h1>
			<p class="mt-1 text-sm text-muted-foreground">{m.pub_to({ project: form.project, workspace: form.workspace })}</p>
		</div>
		{#if sent}
			<div role="status" class="space-y-3 rounded-lg border p-4 text-sm">
				<p>{m.pub_thanks()}</p>
				<button class="text-muted-foreground hover:underline" onclick={() => (sent = false)}>{m.pub_more()}</button>
			</div>
		{:else}
			<form class="space-y-3 text-sm" onsubmit={send}>
				<label class="flex flex-col gap-1"><span>{m.pub_what()}</span><input class="h-10 rounded-md border bg-background px-3" bind:value={title} maxlength="200" required /></label>
				<label class="flex flex-col gap-1"><span>{m.pub_details()}</span><textarea class="min-h-24 rounded-md border bg-background p-2" bind:value={details} maxlength="5000"></textarea></label>
				<label class="flex flex-col gap-1"><span>{m.pub_name()}</span><input class="h-10 rounded-md border bg-background px-3" bind:value={name} maxlength="120" autocomplete="name" /></label>
				<label class="flex flex-col gap-1"><span>{m.pub_email()}</span><input type="email" class="h-10 rounded-md border bg-background px-3" bind:value={email} maxlength="254" autocomplete="email" /></label>
				<!-- A trap for programs: people never see or reach this field. -->
				<div class="absolute -left-[9999px]" aria-hidden="true"><input tabindex="-1" autocomplete="off" bind:value={website} /></div>
				<button class="h-10 rounded-md bg-primary px-4 font-medium text-primary-foreground disabled:opacity-60" disabled={busy}>{m.pub_send()}</button>
				{#if error}<p role="alert" class="text-destructive">{error}</p>{/if}
			</form>
		{/if}
	{/if}
</main>
