<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { favorites, isFavorite, toggleFavorite, type Favorite } from '#lib/favorites.svelte';
	import { errorText } from '#lib/errors';
	import { toast } from 'svelte-sonner';
	import StarIcon from '@lucide/svelte/icons/star';

	let { slug, kind, id }: { slug: string; kind: Favorite['kind']; id: string } = $props();
	const on = $derived((void favorites.items, isFavorite(kind, id)));

	async function press() {
		if (!(await toggleFavorite(slug, kind, id))) toast.error(errorText(null, m.fav_error()));
	}
</script>

<button class="rounded p-1.5 hover:bg-accent {on ? 'text-amber-500' : 'text-muted-foreground'}" aria-pressed={on} aria-label={on ? m.fav_remove() : m.fav_add()} title={on ? m.fav_remove() : m.fav_add()} onclick={press} data-testid="star">
	<StarIcon class="size-4 {on ? 'fill-current' : ''}" />
</button>
