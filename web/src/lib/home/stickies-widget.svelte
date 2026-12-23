<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { errorText } from '#lib/errors';
	import { addSticky, loadStickies, stickies } from '#lib/stickies.svelte';
	import StickyCard from '#lib/stickies/sticky-card.svelte';
	import { Button } from '#lib/components/ui/button';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';

	let { slug }: { slug: string } = $props();
	onMount(() => {
		loadStickies(slug).catch((e) => toast.error(errorText(e, m.st_error_load())));
	});
	async function add() {
		try {
			await addSticky(slug, 'home');
		} catch (e) {
			toast.error(errorText(e, m.st_error_add()));
		}
	}
</script>

<section aria-labelledby="hw-st" data-testid="home-stickies">
	<div class="mb-3 flex items-center justify-between">
		<h2 id="hw-st" class="text-sm font-medium">{m.hw_stickies()}</h2>
		<span class="flex items-center gap-2">
			<a class="text-xs text-muted-foreground underline" href="/app/{slug}/stickies">{m.home_stickies_all()}</a>
			<Button variant="outline" size="sm" onclick={add}><PlusIcon class="size-3.5" /> {m.home_stickies_add()}</Button>
		</span>
	</div>
	<div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
		{#each stickies.items.slice(0, 6) as s (s.id)}
			<StickyCard {slug} sticky={s} surface="home" />
		{:else}
			{#if !stickies.loading}<p class="text-sm text-muted-foreground sm:col-span-2 lg:col-span-3">{m.home_stickies_none()}</p>{/if}
		{/each}
	</div>
</section>
