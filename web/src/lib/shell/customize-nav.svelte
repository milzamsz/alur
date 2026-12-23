<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { errorText } from '#lib/errors';
	import { prefs, saveNav } from '#lib/preferences.svelte';
	import { arrange, canHide, defaults, effective, move, orderOf, type NavKey } from '#lib/nav-model';
	import * as Dialog from '#lib/components/ui/dialog';
	import { Button } from '#lib/components/ui/button';
	import ChevronUpIcon from '@lucide/svelte/icons/chevron-up';
	import ChevronDownIcon from '@lucide/svelte/icons/chevron-down';
	import { toast } from 'svelte-sonner';

	let { open = $bindable(false), slug, names }: { open: boolean; slug: string; names: Record<NavKey, string> } = $props();

	// The panel edits a copy; nothing changes until Save.
	let order = $state<string[]>([]);
	let hidden = $state<string[]>([]);
	let busy = $state(false);
	$effect(() => {
		if (open) {
			order = orderOf(prefs.nav.order, prefs.nav.hidden);
			hidden = [...effective(prefs.nav.order, prefs.nav.hidden).hidden];
		}
	});

	const sections = $derived(
		(['main', 'workspace'] as const).map((s) => {
			const a = arrange(s, order, hidden);
			return [...a.shown, ...a.more];
		})
	);
	const toggle = (k: NavKey) => (hidden = hidden.includes(k) ? hidden.filter((x) => x !== k) : [...hidden, k]);

	async function save() {
		busy = true;
		try {
			await saveNav(slug, { order: orderOf(order, hidden), hidden: hidden.filter((k) => defaults.some((d) => d.key === k)) });
			open = false;
			toast.success(m.cust_saved());
		} catch (e) {
			toast.error(errorText(e, m.cust_error()));
		} finally {
			busy = false;
		}
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="max-w-md">
		<Dialog.Title>{m.cust_title()}</Dialog.Title>
		<Dialog.Description>{m.cust_hint()}</Dialog.Description>
		<div class="space-y-4">
			{#each sections as keys, n (n)}
				<ul class="divide-y rounded-lg border" data-testid="customize-{n === 0 ? 'main' : 'workspace'}">
					{#each keys as k, i (k)}
						<li class="flex items-center gap-2 px-3 py-1.5 text-sm">
							<input type="checkbox" id="cust-{k}" class="size-4" checked={!hidden.includes(k)} disabled={!canHide(k)} aria-label={m.cust_show({ item: names[k] })} onchange={() => toggle(k)} />
							<label for="cust-{k}" class="flex-1">{names[k]}</label>
							<button class="grid size-7 place-items-center rounded hover:bg-accent disabled:opacity-30" disabled={i === 0} aria-label={m.cust_move_up({ item: names[k] })} onclick={() => (order = move(order, hidden, k, -1))}><ChevronUpIcon class="size-4" /></button>
							<button class="grid size-7 place-items-center rounded hover:bg-accent disabled:opacity-30" disabled={i === keys.length - 1} aria-label={m.cust_move_down({ item: names[k] })} onclick={() => (order = move(order, hidden, k, 1))}><ChevronDownIcon class="size-4" /></button>
						</li>
					{/each}
				</ul>
			{/each}
		</div>
		<div class="flex justify-between gap-2">
			<Button variant="ghost" onclick={() => ((order = []), (hidden = [...effective([], []).hidden]))}>{m.cust_reset()}</Button>
			<Button onclick={save} disabled={busy} aria-busy={busy}>{m.cust_save()}</Button>
		</div>
	</Dialog.Content>
</Dialog.Root>
