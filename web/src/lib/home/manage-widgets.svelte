<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { errorText } from '#lib/errors';
	import { prefs, saveHome } from '#lib/preferences.svelte';
	import { arrangeWidgets, moveWidget, widgets, type WidgetKey } from '#lib/home-model';
	import * as Dialog from '#lib/components/ui/dialog';
	import { Button } from '#lib/components/ui/button';
	import ChevronUpIcon from '@lucide/svelte/icons/chevron-up';
	import ChevronDownIcon from '@lucide/svelte/icons/chevron-down';
	import { toast } from 'svelte-sonner';

	let { open = $bindable(false), slug, names }: { open: boolean; slug: string; names: Record<WidgetKey, string> } = $props();

	// The dialog edits a copy; nothing changes until Save.
	let order = $state<string[]>([]);
	let hidden = $state<string[]>([]);
	let busy = $state(false);
	$effect(() => {
		if (open) {
			order = [...prefs.home.order];
			hidden = [...prefs.home.hidden];
		}
	});
	const list = $derived.by(() => {
		const a = arrangeWidgets(order, hidden);
		return [...a.shown, ...a.more];
	});
	const toggle = (k: WidgetKey) => (hidden = hidden.includes(k) ? hidden.filter((x) => x !== k) : [...hidden, k]);

	async function save() {
		busy = true;
		try {
			const a = arrangeWidgets(order, hidden);
			await saveHome(slug, { order: [...a.shown, ...a.more], hidden: hidden.filter((k) => (widgets as readonly string[]).includes(k)) });
			open = false;
			toast.success(m.home_manage_saved());
		} catch (e) {
			toast.error(errorText(e, m.home_manage_error()));
		} finally {
			busy = false;
		}
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="sm:max-w-md">
		<Dialog.Title>{m.home_manage_title()}</Dialog.Title>
		<Dialog.Description>{m.home_manage_hint()}</Dialog.Description>
		<ul class="divide-y rounded-lg border" data-testid="manage-widgets">
			{#each list as k, i (k)}
				<li class="flex items-center gap-2 px-3 py-1.5 text-sm">
					<input type="checkbox" id="hw-{k}" class="size-4" checked={!hidden.includes(k)} aria-label={m.home_show({ widget: names[k] })} onchange={() => toggle(k)} />
					<label for="hw-{k}" class="flex-1">{names[k]}</label>
					<button class="grid size-7 place-items-center rounded hover:bg-accent disabled:opacity-30" disabled={i === 0} aria-label={m.cust_move_up({ item: names[k] })} onclick={() => (order = moveWidget(order, hidden, k, -1))}><ChevronUpIcon class="size-4" /></button>
					<button class="grid size-7 place-items-center rounded hover:bg-accent disabled:opacity-30" disabled={i === list.length - 1} aria-label={m.cust_move_down({ item: names[k] })} onclick={() => (order = moveWidget(order, hidden, k, 1))}><ChevronDownIcon class="size-4" /></button>
				</li>
			{/each}
		</ul>
		<div class="flex justify-between gap-2">
			<Button variant="ghost" onclick={() => ((order = []), (hidden = []))}>{m.cust_reset()}</Button>
			<Button onclick={save} disabled={busy} aria-busy={busy}>{m.cust_save()}</Button>
		</div>
	</Dialog.Content>
</Dialog.Root>
