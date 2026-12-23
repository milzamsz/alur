<!-- Adapted from Edra shadcn SlashCommand.svelte at 2b9b02599bb8775a3718defc70364101e656105d. See LICENSE. -->
<script lang="ts" generics="Command extends { id: string; label: string; group: string; icon: string }">
	import type { SlashAnchor } from '#lib/slash/tiptap-slash';
	import { m } from '#lib/paraglide/messages.js';

	// The list of commands under the cursor. The keyboard is handled by whoever owns the text; this shows the list.
	let { items, index, anchor, onpick, onhighlight }: { items: Command[]; index: number; anchor: SlashAnchor; onpick: (c: Command) => void; onhighlight: (index: number) => void } = $props();
	let list = $state<HTMLElement>();
	let box = $state<HTMLElement>();
	// The list is placed from the caret in viewport coordinates, in a layer of its own on the page. Inside a dialog (which
	// is transformed) a floating layer would be measured from the dialog and land far from the text.
	let place = $state({ left: 0, top: 0, maxHeight: 288 });
	function reposition() {
		if (!box) return;
		const caret = anchor.getBoundingClientRect();
		const gap = 4;
		const pad = 8;
		const width = box.offsetWidth;
		const wanted = Math.min(box.scrollHeight, 288);
		const below = window.innerHeight - caret.bottom - gap - pad;
		const above = caret.top - gap - pad;
		const up = below < wanted && above > below;
		const maxHeight = Math.max(96, Math.min(288, up ? above : below));
		const height = Math.min(wanted, maxHeight);
		place = {
			left: Math.max(pad, Math.min(caret.left, window.innerWidth - width - pad)),
			top: up ? caret.top - gap - height : caret.bottom + gap,
			maxHeight
		};
	}
	function toBody(node: HTMLElement) {
		document.body.appendChild(node);
		return { destroy: () => node.remove() };
	}
	$effect(() => {
		void anchor;
		void items;
		reposition();
	});
	$effect(() => {
		const again = () => reposition();
		window.addEventListener('resize', again);
		window.addEventListener('scroll', again, true);
		return () => {
			window.removeEventListener('resize', again);
			window.removeEventListener('scroll', again, true);
		};
	});
	$effect(() => {
		void index;
		const option = list?.querySelector('[aria-selected="true"]');
		if (!list || !option) return;
		const item = option.getBoundingClientRect();
		const bounds = list.getBoundingClientRect();
		if (item.top < bounds.top) list.scrollTop += item.top - bounds.top;
		else if (item.bottom > bounds.bottom) list.scrollTop += item.bottom - bounds.bottom;
	});
</script>

<!-- pointer-events: a modal dialog switches them off for everything outside it, and this list sits outside. -->
<div
	use:toBody
	bind:this={box}
	role="presentation"
	aria-label={m.sl_menu()}
	class="fixed z-[100] w-60 max-w-[calc(100vw-1rem)] overflow-hidden rounded-md border bg-popover text-popover-foreground shadow-lg"
	style:left="{place.left}px"
	style:top="{place.top}px"
	style:pointer-events="auto"
	data-testid="slash-menu"
>
	<ul bind:this={list} role="listbox" aria-label={m.sl_menu()} class="overflow-y-auto p-1" style:max-height="{place.maxHeight}px">
		{#each items as c, i (c.id)}
			{#if i === 0 || items[i - 1].group !== c.group}<li role="presentation" class="px-2 pt-2 pb-1 text-xs text-muted-foreground {i ? 'mt-1 border-t' : ''}">{c.group}</li>{/if}
			<li role="presentation">
				<button
					type="button"
					role="option"
					tabindex="-1"
					aria-selected={i === index}
					class="relative flex w-full cursor-default select-none items-center gap-2 rounded-md px-2 py-1.5 text-start text-sm outline-hidden transition-colors {i === index ? 'bg-accent text-accent-foreground' : 'text-popover-foreground hover:bg-accent hover:text-accent-foreground'}"
					onpointerenter={() => onhighlight(i)}
					onmousedown={(event) => event.preventDefault()}
					onclick={() => onpick(c)}
				>
					<span class="pointer-events-none w-6 shrink-0 text-center text-xs text-muted-foreground" aria-hidden="true">{c.icon}</span>
					<span>{c.label}</span>
				</button>
			</li>
		{:else}
			<li class="px-3 py-2 text-sm text-muted-foreground">{m.sl_none()}</li>
		{/each}
	</ul>
</div>
