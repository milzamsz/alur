<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import PagesView from '#lib/pages/pages-view.svelte';
</script>

<PagesView />

<svelte:head>
	<title>{m.title_wiki()}</title>
</svelte:head>
