<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import PagesView from '#lib/pages/pages-view.svelte';
</script>

{#key page.params.ref}
	<PagesView project={page.params.ref} />
{/key}

<svelte:head>
	<title>{m.title_pages()}</title>
</svelte:head>
