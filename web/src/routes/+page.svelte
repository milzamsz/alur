<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { goto } from '$app/navigation';
	import { ApiError, client, ok } from '#lib/api';
	import { loadSession, session } from '#lib/session.svelte';
	import { onMount } from 'svelte';

	let message = $state('');

	onMount(async () => {
		if (!(await loadSession())) return goto('/auth', { replaceState: true });
		let target: string | undefined;
		let token: string | null = null;
		try {
			token = sessionStorage.getItem('alur_invite');
		} catch {
			token = null;
		}
		if (token) {
			try {
				const r = await ok(client.POST('/api/v2/invitations/accept', { body: { token } }));
				await loadSession();
				target = r.workspace;
			} catch (e) {
				message = e instanceof ApiError && e.status === 403 ? m.invite_wrong_email() : m.invite_invalid();
			} finally {
				try {
					sessionStorage.removeItem('alur_invite');
				} catch {
					/* nothing to clear */
				}
			}
		}
		if (message) return; // stay on this page so the reason can be read
		let next: string | null = null;
		try {
			next = sessionStorage.getItem('alur_next');
			sessionStorage.removeItem('alur_next');
		} catch {
			next = null;
		}
		if (next?.startsWith('/oauth/consent?')) return goto(next, { replaceState: true }); // an MCP client was waiting for the sign-in
		const ws = target ?? session.workspaces[0]?.slug;
		goto(ws ? `/app/${ws}` : '/workspaces/new', { replaceState: true });
	});
</script>

{#if message}
	<main class="grid min-h-screen place-items-center p-4">
		<div class="max-w-sm text-center">
			<p class="text-sm" role="alert">{message}</p>
			<a class="mt-4 inline-block text-sm underline" href="/">{m.common_continue()}</a>
		</div>
	</main>
{:else}
	<p class="p-8 text-sm text-muted-foreground">{m.common_loading()}</p>
{/if}
