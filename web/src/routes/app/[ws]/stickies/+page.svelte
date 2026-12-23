<script lang="ts">
	import EmptyStep from '#lib/components/app/empty-step.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { errorText } from '#lib/errors';
	import { addSticky, loadStickies, stickies } from '#lib/stickies.svelte';
	import StickyCard from '#lib/stickies/sticky-card.svelte';
	import { Button } from '#lib/components/ui/button';
	import SearchIcon from '@lucide/svelte/icons/search';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';

	const slug = $derived(page.params.ws ?? '');
	let q = $state('');
	let timer: ReturnType<typeof setTimeout> | undefined;

	async function load() {
		try {
			await loadStickies(slug, q);
		} catch (e) {
			toast.error(errorText(e, m.st_error_load()));
		}
	}
	onMount(() => {
		load();
		return () => clearTimeout(timer);
	});
	function search() {
		clearTimeout(timer);
		timer = setTimeout(load, 250);
	}
	async function add() {
		try {
			await addSticky(slug, 'page');
		} catch (e) {
			toast.error(errorText(e, m.st_error_add()));
		}
	}
</script>

<div class="flex h-full flex-col">
	<header class="flex h-12 shrink-0 items-center gap-2 border-b px-4 text-sm">
		<span class="font-medium">{m.st_title()}</span>
		<span class="ml-2 hidden text-xs text-muted-foreground md:inline">{m.st_hint()}</span>
		<div class="ml-auto flex items-center gap-2">
			<label class="relative">
				<SearchIcon class="pointer-events-none absolute left-2 top-2 size-4 text-muted-foreground" aria-hidden="true" />
				<input type="search" class="h-8 w-44 rounded-md border bg-background pl-8 pr-2 text-sm" aria-label={m.st_search()} placeholder={m.st_search()} bind:value={q} oninput={search} />
			</label>
			<Button onclick={add}><PlusIcon class="size-4" /> {m.st_add()}</Button>
		</div>
	</header>
	<div class="flex-1 overflow-y-auto p-4">
		<div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4" data-testid="stickies">
			{#each stickies.items as s (s.id)}
				<StickyCard {slug} sticky={s} surface="page" />
			{/each}
		</div>
		{#if !stickies.loading && stickies.items.length === 0}
			{#if q.trim()}
				<EmptyStep text={m.st_none_found()} label={m.st_clear_search()} onclick={() => { q = ''; search(); }} />
			{:else}
				<EmptyStep text={m.st_none()} label={m.st_first()} onclick={add} />
			{/if}
		{/if}
	</div>
</div>

<svelte:head>
	<title>{m.st_title()}</title>
</svelte:head>
