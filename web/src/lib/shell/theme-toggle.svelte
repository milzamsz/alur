<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import SunIcon from '@lucide/svelte/icons/sun';
	import MoonIcon from '@lucide/svelte/icons/moon';
	import { onMount } from 'svelte';

	// theme.js (loaded before the page) owns the saved choice and the class on <html>; this only shows and flips it.
	let dark = $state(false);
	onMount(() => {
		const read = () => (dark = document.documentElement.classList.contains('dark'));
		read();
		document.addEventListener('theme-changed', read);
		return () => document.removeEventListener('theme-changed', read);
	});
</script>

<button class="grid size-8 place-items-center rounded-md hover:bg-accent" data-theme-switcher aria-label={dark ? m.theme_to_light() : m.theme_to_dark()} title={dark ? m.theme_to_light() : m.theme_to_dark()}>
	{#if dark}<SunIcon class="size-4" />{:else}<MoonIcon class="size-4" />{/if}
</button>
