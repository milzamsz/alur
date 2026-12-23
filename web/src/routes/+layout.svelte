<script lang="ts">
	import '../app.css';
	import { Toaster } from 'svelte-sonner';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import ConfirmHost from '#lib/confirm-host.svelte';
	let { children } = $props();

	// The page says which language it is in, for screen readers and for the browser's own tools.
	$effect(() => {
		document.documentElement.lang = getLocale();
	});
</script>

{@render children()}
<ConfirmHost />
<!-- Plain toasts: the rich colours (green on pale green) are below the contrast an AA reader needs. -->
<!-- Messages appear at the top, below the top bar, so they never cover the work or the composer at the bottom. -->
<Toaster position="top-center" offset={56} />

<svelte:head>
	<title>Alur</title>
</svelte:head>
