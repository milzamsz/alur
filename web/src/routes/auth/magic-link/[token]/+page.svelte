<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { ApiError, client, ok } from '#lib/api';
	import { Button } from '#lib/components/ui/button';
	import { onMount } from 'svelte';

	let error = $state('');

	onMount(async () => {
		try {
			await ok(client.POST('/api/v2/auth/magic-link/consume', { body: { token: page.params.token ?? '' } }));
			goto('/', { replaceState: true });
		} catch (e) {
			error = e instanceof ApiError && e.code === 'validation_failed' ? m.magic_invalid() : m.magic_failed();
		}
	});
</script>

<main class="grid min-h-screen place-items-center p-4">
	{#if error}
		<div class="text-center">
			<p class="text-sm" role="alert">{error}</p>
			<Button class="mt-4" href="/auth">{m.magic_request_new()}</Button>
		</div>
	{:else}
		<p class="text-sm text-muted-foreground">{m.magic_signing_in()}</p>
	{/if}
</main>

<svelte:head>
	<title>{m.title_signing_in()}</title>
</svelte:head>
