<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import AuthForm from '#lib/auth/auth-form.svelte';
</script>

<AuthForm mode="signin" />

<svelte:head>
	<title>{m.title_signin()}</title>
</svelte:head>
