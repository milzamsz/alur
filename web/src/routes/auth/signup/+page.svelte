<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import AuthForm from '#lib/auth/auth-form.svelte';
</script>

<AuthForm mode="signup" />

<svelte:head>
	<title>{m.title_signup()}</title>
</svelte:head>
