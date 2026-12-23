<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { goto } from '$app/navigation';
	import { ApiError, client, ok } from '#lib/api';
	import { Button } from '#lib/components/ui/button';
	import { Input } from '#lib/components/ui/input';
	import { loadSession, session } from '#lib/session.svelte';
	import { onMount } from 'svelte';
	import { createForm } from '#lib/forms/form.svelte';
	import FieldError from '#lib/forms/field-error.svelte';
	import { newWorkspace } from '#lib/forms/schemas';
	import type { Workspace } from '#lib/types';

	let name = $state('');
	let slug = $state('');
	let touched = $state(false);

	// Opened directly (a bookmark, a reload) there is no session yet, and so no anti-forgery token to send.
	// Without one the server would refuse the creation; someone not signed in belongs on the sign-in page.
	onMount(async () => {
		if (!session.loaded && !(await loadSession())) goto('/auth', { replaceState: true });
	});

	$effect(() => {
		if (!touched) slug = name.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 39);
	});

	const form = createForm({
		schema: newWorkspace,
		values: () => ({ name, slug }),
		submit: async (v) => {
			const ws = await ok(client.POST('/api/v2/workspaces', { body: v }));
			await loadSession();
			goto(`/app/${ws.slug}`);
		}
	});
</script>

<main class="grid min-h-screen place-items-center bg-muted/30 p-4">
	<form class="w-full max-w-sm space-y-3 rounded-xl border bg-card p-8" onsubmit={form.submit} novalidate>
		<h1 class="text-xl font-semibold">{m.workspace_new_heading()}</h1>
		<div>
			<Input {...form.field('name')} placeholder={m.workspace_new_name()} aria-label={m.workspace_new_name()} bind:value={name} />
			<FieldError name="name" error={form.errors.name} />
		</div>
		<div>
			<Input {...form.field('slug')} placeholder={m.workspace_new_address()} aria-label={m.workspace_new_address()} bind:value={slug} oninput={() => (touched = true)} />
			<FieldError name="slug" error={form.errors.slug} />
		</div>
		{#if form.formError && Object.keys(form.errors).length === 0}<p class="text-sm text-destructive" role="alert">{form.formError}</p>{/if}
		<Button type="submit" class="w-full" aria-busy={form.busy} disabled={form.busy}>{m.workspace_new_create()}</Button>
	</form>
</main>

<svelte:head>
	<title>{m.title_new_workspace()}</title>
</svelte:head>
