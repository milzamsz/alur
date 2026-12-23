<script lang="ts">
	import { confirmDialog } from '#lib/confirm.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { errorText } from '#lib/errors';
	import { palette, colours, removeSticky, saveSticky, stickies, type Colour, type Sticky, type Surface } from '#lib/stickies.svelte';
	import { checklist, lines, spans, toggle, wrap } from '#lib/sticky-text';
	import BoldIcon from '@lucide/svelte/icons/bold';
	import ItalicIcon from '@lucide/svelte/icons/italic';
	import ListChecksIcon from '@lucide/svelte/icons/list-checks';
	import PaletteIcon from '@lucide/svelte/icons/palette';
	import TrashIcon from '@lucide/svelte/icons/trash-2';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu';
	import { onMount, tick, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';

	let { slug, sticky, surface }: { slug: string; sticky: Sticky; surface: Surface } = $props();

	let editing = $state(false);
	// the text starts as the note's and is then edited here; later changes from elsewhere are picked up below
	let text = $state(untrack(() => sticky.body));
	let box = $state<HTMLTextAreaElement | null>(null);
	let timer: ReturnType<typeof setTimeout> | undefined;
	let saved = untrack(() => sticky.body);

	const names: Record<Colour, () => string> = { yellow: m.c_yellow, orange: m.c_orange, red: m.c_red, pink: m.c_pink, purple: m.c_purple, blue: m.c_blue, teal: m.c_teal, green: m.c_green, gray: m.c_gray };

	// A note changed elsewhere (a tick in the panel, the page) shows here too, unless it is being typed in.
	$effect(() => {
		if (!editing && sticky.body !== saved) {
			text = sticky.body;
			saved = sticky.body;
		}
	});

	async function flush() {
		clearTimeout(timer);
		if (text === saved) return;
		const body = text;
		try {
			await saveSticky(slug, sticky.id, { body });
			saved = body;
		} catch (e) {
			toast.error(errorText(e, m.st_error_save()));
		}
	}
	function edit() {
		editing = true;
		tick().then(() => {
			box?.focus();
			box?.setSelectionRange(text.length, text.length);
		});
	}
	function typed() {
		clearTimeout(timer);
		timer = setTimeout(flush, 700);
	}
	async function leave() {
		await flush();
		editing = false;
	}
	onMount(() => {
		if (stickies.fresh === `${surface}:${sticky.id}`) {
			stickies.fresh = '';
			edit();
		}
		return () => clearTimeout(timer);
	});

	function apply(r: { body: string; start: number; end: number }) {
		text = r.body;
		typed();
		tick().then(() => {
			box?.focus();
			box?.setSelectionRange(r.start, r.end);
		});
	}
	const mark = (marker: string) => apply(wrap(text, box?.selectionStart ?? text.length, box?.selectionEnd ?? text.length, marker));
	function list() {
		const r = checklist(text, box?.selectionStart ?? text.length);
		apply({ body: r.body, start: r.caret, end: r.caret });
	}
	async function tick1(index: number) {
		const next = toggle(sticky.body, index);
		try {
			await saveSticky(slug, sticky.id, { body: next });
		} catch (e) {
			toast.error(errorText(e, m.st_error_save()));
		}
	}
	async function recolour(c: Colour) {
		try {
			await saveSticky(slug, sticky.id, { color: c });
		} catch (e) {
			toast.error(errorText(e, m.st_error_save()));
		}
	}
	async function remove() {
		if (!(await confirmDialog({ title: m.st_confirm(), action: m.confirm_delete() }))) return;
		try {
			await removeSticky(slug, sticky.id);
		} catch (e) {
			toast.error(errorText(e, m.st_error_delete()));
		}
	}
	const rows = $derived(lines(sticky.body));
</script>

<article class="flex min-h-48 flex-col rounded-lg p-3 text-sm shadow-xs {palette[sticky.color].card}" data-testid="sticky" data-color={sticky.color} onfocusout={(e) => { if (editing && !e.currentTarget.contains(e.relatedTarget as Node | null)) leave(); }}>
	<div class="flex-1">
		{#if editing}
			<textarea bind:this={box} class="h-full min-h-32 w-full resize-none bg-transparent outline-none placeholder:opacity-60" aria-label={m.st_text()} placeholder={m.st_placeholder()} bind:value={text} oninput={typed} onkeydown={(e) => e.key === 'Escape' && leave()}></textarea>
		{:else}
			<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -- the pencil button below opens the editor from the keyboard -->
			<div class="min-h-32 cursor-text space-y-0.5" onclick={(e) => { if (!(e.target as HTMLElement).closest('input')) edit(); }}>
				{#each rows as l (l.index)}
					{#if l.check}
						<label class="flex items-start gap-2"><input type="checkbox" class="mt-0.5 size-4" checked={l.checked} aria-label={m.st_tick({ task: l.text })} onchange={() => tick1(l.index)} /><span class={l.checked ? 'line-through opacity-75' : ''}>{#each spans(l.text) as s, i (i)}{#if s.bold}<strong>{s.text}</strong>{:else if s.italic}<em>{s.text}</em>{:else}{s.text}{/if}{/each}</span></label>
					{:else if l.text}
						<p class="whitespace-pre-wrap break-words">{#each spans(l.text) as s, i (i)}{#if s.bold}<strong>{s.text}</strong>{:else if s.italic}<em>{s.text}</em>{:else}{s.text}{/if}{/each}</p>
					{:else}
						<p class="h-4"></p>
					{/if}
				{/each}
				{#if !sticky.body}<p class="opacity-75">{m.st_placeholder()}</p>{/if}
			</div>
		{/if}
	</div>
	<div class="mt-2 flex items-center gap-0.5">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger class="grid size-7 place-items-center rounded hover:bg-black/10 dark:hover:bg-white/10" aria-label={m.st_color()} title={m.st_color()}><PaletteIcon class="size-4" /></DropdownMenu.Trigger>
			<DropdownMenu.Content align="start" class="p-2">
				<div class="grid grid-cols-5 gap-1.5">
					{#each colours as c (c)}
						<DropdownMenu.Item class="grid size-6 place-items-center rounded-full p-0" onclick={() => recolour(c)} aria-label={m.st_color_name({ name: names[c]() })}><span class="size-5 rounded-full border {palette[c].swatch} {sticky.color === c ? 'ring-2 ring-foreground' : ''}"></span></DropdownMenu.Item>
					{/each}
				</div>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
		{#if editing}
			<button class="grid size-7 place-items-center rounded hover:bg-black/10 dark:hover:bg-white/10" aria-label={m.st_bold()} title={m.st_bold()} onmousedown={(e) => e.preventDefault()} onclick={() => mark('**')}><BoldIcon class="size-4" /></button>
			<button class="grid size-7 place-items-center rounded hover:bg-black/10 dark:hover:bg-white/10" aria-label={m.st_italic()} title={m.st_italic()} onmousedown={(e) => e.preventDefault()} onclick={() => mark('_')}><ItalicIcon class="size-4" /></button>
			<button class="grid size-7 place-items-center rounded hover:bg-black/10 dark:hover:bg-white/10" aria-label={m.st_checklist()} title={m.st_checklist()} onmousedown={(e) => e.preventDefault()} onclick={list}><ListChecksIcon class="size-4" /></button>
		{:else}
			<button class="rounded px-2 py-1 text-xs opacity-70 hover:bg-black/10 hover:opacity-100 dark:hover:bg-white/10" onclick={edit}>{m.st_edit()}</button>
		{/if}
		<button class="ml-auto grid size-7 place-items-center rounded hover:bg-black/10 dark:hover:bg-white/10" aria-label={m.st_delete()} title={m.st_delete()} onclick={remove}><TrashIcon class="size-4" /></button>
	</div>
</article>
