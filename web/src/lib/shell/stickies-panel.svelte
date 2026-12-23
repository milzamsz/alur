<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { errorText } from '#lib/errors';
	import { addSticky, loadStickies, stickies } from '#lib/stickies.svelte';
	import StickyCard from '#lib/stickies/sticky-card.svelte';
	import { Button } from '#lib/components/ui/button';
	import * as Sheet from '#lib/components/ui/sheet';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import { toast } from 'svelte-sonner';

	let { open = $bindable(false), slug }: { open: boolean; slug: string } = $props();

	// The same notes as the Stickies page, in a panel that opens over whatever the person is doing.
	$effect(() => {
		if (open) loadStickies(slug).catch((e) => toast.error(errorText(e, m.st_error_load())));
	});
	async function add() {
		try {
			await addSticky(slug, 'panel');
		} catch (e) {
			toast.error(errorText(e, m.st_error_add()));
		}
	}
</script>

<Sheet.Root bind:open>
	<Sheet.Content side="right" class="w-full gap-0 sm:max-w-md">
		<Sheet.Header class="flex-row items-center justify-between border-b">
			<Sheet.Title>{m.st_title()}</Sheet.Title>
			<Button size="sm" onclick={add} class="mr-8"><PlusIcon class="size-4" /> {m.st_add()}</Button>
			<Sheet.Description class="sr-only">{m.st_hint()}</Sheet.Description>
		</Sheet.Header>
		<div class="flex-1 space-y-3 overflow-y-auto p-4" data-testid="stickies-panel">
			{#each stickies.items as s (s.id)}
				<StickyCard {slug} sticky={s} surface="panel" />
			{/each}
			{#if !stickies.loading && stickies.items.length === 0}
				<p class="py-12 text-center text-sm text-muted-foreground">{m.st_none()}</p>
			{/if}
		</div>
	</Sheet.Content>
</Sheet.Root>
