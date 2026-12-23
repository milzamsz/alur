<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { client, ok } from '#lib/api';
	import { typing } from '#lib/mentions';
	import { onMount, tick } from 'svelte';
	import type { components } from '#lib/api/schema';

	type Member = components['schemas']['Member'];
	let { slug, value = $bindable(''), label, placeholder = '' }: { slug: string; value: string; label: string; placeholder?: string } = $props();

	let members = $state<Member[]>([]);
	let box = $state<HTMLTextAreaElement>();
	let caret = $state(0);
	let index = $state(0);
	let dismissed = $state(false);
	const id = `mention-${Math.random().toString(36).slice(2, 8)}`;

	onMount(async () => {
		try {
			members = (await ok(client.GET('/api/v2/workspaces/{ws}/members', { params: { path: { ws: slug } } }))).items;
		} catch {
			members = []; // a guest does not see the list: the box still works, without suggestions
		}
	});

	const t = $derived(typing(value, caret));
	const options = $derived.by(() => {
		if (!t || dismissed) return [];
		const q = t.query.toLowerCase();
		return members.filter((p) => p.email.toLowerCase().startsWith(q) || p.name.toLowerCase().split(/\s+/).some((w) => w.startsWith(q)) || p.email.toLowerCase().includes('@' + q)).slice(0, 6);
	});
	const open = $derived(options.length > 0);
	$effect(() => {
		void t?.query;
		index = 0;
		dismissed = false;
	});

	function sync() {
		caret = box?.selectionStart ?? 0;
	}
	async function pick(p: Member) {
		if (!t) return;
		const before = value.slice(0, t.start);
		const after = value.slice(caret);
		value = `${before}@${p.email} ${after}`;
		const at = before.length + p.email.length + 2;
		await tick();
		box?.focus();
		box?.setSelectionRange(at, at);
		caret = at;
	}
	function key(e: KeyboardEvent) {
		if (!open) return;
		if (e.key === 'ArrowDown') (e.preventDefault(), (index = Math.min(index + 1, options.length - 1)));
		else if (e.key === 'ArrowUp') (e.preventDefault(), (index = Math.max(index - 1, 0)));
		else if (e.key === 'Enter' || e.key === 'Tab') (e.preventDefault(), pick(options[index]));
		else if (e.key === 'Escape') (e.preventDefault(), (dismissed = true));
	}
</script>

<div class="relative">
	<textarea
		bind:this={box}
		class="min-h-16 w-full rounded-md border bg-transparent p-2 text-sm"
		aria-label={label}
		{placeholder}
		aria-autocomplete="list"
		aria-controls={open ? id : undefined}
		aria-activedescendant={open ? `${id}-${index}` : undefined}
		bind:value
		onkeydown={key}
		onkeyup={sync}
		onclick={sync}
		oninput={sync}
	></textarea>
	{#if open}
		<ul {id} role="listbox" aria-label={m.mention_people()} class="absolute left-0 right-0 z-20 mt-1 max-h-56 overflow-y-auto rounded-md border bg-popover p-1 text-sm shadow-md">
			{#each options as p, i (p.user_id)}
				<!-- svelte-ignore a11y_click_events_have_key_events -- the keyboard works from the textarea above -->
				<li id="{id}-{i}" role="option" aria-selected={i === index} class="flex cursor-pointer items-center justify-between gap-3 rounded px-2 py-1.5 {i === index ? 'bg-accent' : ''}" onmousedown={(e) => (e.preventDefault(), pick(p))}>
					<span class="truncate">{p.name || p.email}</span>
					<span class="truncate text-xs text-muted-foreground">{p.email}</span>
				</li>
			{/each}
		</ul>
	{/if}
</div>
