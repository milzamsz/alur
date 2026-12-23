<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { onMount } from 'svelte';

	// The link from the e-mail. The token waits in the browser while the person signs in,
	// and the home page accepts it once they are in.
	onMount(() => {
		try {
			sessionStorage.setItem('alur_invite', page.params.token ?? '');
		} catch {
			/* private mode: the person can open the link again after signing in */
		}
		goto('/', { replaceState: true });
	});
</script>

<p class="p-8 text-sm text-muted-foreground">{m.invitation_opening()}</p>

<svelte:head>
	<title>{m.title_invitation()}</title>
</svelte:head>
