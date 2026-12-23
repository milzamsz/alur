<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { formatDate, isOverdue } from '#lib/priority';
	import type { State, WorkItem } from '#lib/types';
	import { addDays, barPlace, span, startOfWeek } from './dates';
	import { colourOrFallback, textOn } from './color';
	import ChevronLeft from '@lucide/svelte/icons/chevron-left';
	import ChevronRight from '@lucide/svelte/icons/chevron-right';

	let { items, states, open, peekSeq = 0 }: { items: WorkItem[]; states: State[]; open: (item: WorkItem) => void; peekSeq?: number } = $props();

	const WEEKS = 12;
	const DAYS = WEEKS * 7;
	const today = new Date().toISOString().slice(0, 10);
	const dated = $derived(items.filter((i) => span(i)).sort((a, b) => span(a)!.from.localeCompare(span(b)!.from) || a.sequence - b.sequence));
	const undated = $derived(items.filter((i) => !span(i)));
	// the window opens a week before the first thing that starts, or this week when nothing is dated
	let shift = $state(0);
	const origin = $derived(startOfWeek(dated.length ? (span(dated[0])!.from < today ? span(dated[0])!.from : today) : today));
	const start = $derived(addDays(origin, shift * 28));
	const weeks = $derived(Array.from({ length: WEEKS }, (_, i) => addDays(start, i * 7)));
	const visible = $derived(dated.map((item) => ({ item, place: barPlace(span(item)!, start, DAYS) })).filter((r) => r.place));
	const hidden = $derived(dated.length - visible.length);
	const todayPlace = $derived(barPlace({ from: today, to: today }, start, DAYS));
	const stateOf = (id: string) => states.find((s) => s.id === id);
	const week = (d: string) => new Intl.DateTimeFormat(getLocale(), { month: 'short', day: 'numeric', timeZone: 'UTC' }).format(new Date(d + 'T00:00:00Z'));
	const label = (i: WorkItem) => {
		const s = span(i)!;
		return s.from === s.to ? `${i.identifier} ${i.title}, ${formatDate(s.from)}` : `${i.identifier} ${i.title}, ${formatDate(s.from)} – ${formatDate(s.to)}`;
	};
</script>

<div class="flex min-h-0 flex-1 flex-col" data-testid="timeline">
	<div class="flex items-center gap-2 border-b px-4 py-2">
		<button class="rounded p-1.5 hover:bg-accent" aria-label={m.tl_prev()} onclick={() => (shift -= 1)}><ChevronLeft class="size-4" /></button>
		<span class="min-w-48 text-center text-sm font-medium" aria-live="polite" data-testid="timeline-range">{m.tl_range({ from: week(weeks[0]), to: week(addDays(start, DAYS - 1)) })}</span>
		<button class="rounded p-1.5 hover:bg-accent" aria-label={m.tl_next()} onclick={() => (shift += 1)}><ChevronRight class="size-4" /></button>
		<button class="rounded border px-2 py-1 text-xs hover:bg-accent" onclick={() => (shift = 0)}>{m.cal_today()}</button>
		{#if hidden}<span class="ml-auto text-xs text-muted-foreground">{m.tl_outside({ count: hidden })}</span>{/if}
	</div>
	<div class="flex-1 overflow-auto">
		<div class="min-w-[56rem]">
			<div class="sticky top-0 z-10 flex border-b bg-muted/60 text-xs text-muted-foreground backdrop-blur" aria-hidden="true">
				<div class="w-64 shrink-0 px-4 py-1.5"></div>
				<div class="relative grid flex-1" style="grid-template-columns: repeat({WEEKS}, 1fr)">
					{#each weeks as w (w)}<div class="border-l px-1 py-1.5">{week(w)}</div>{/each}
				</div>
			</div>
			<ul>
				{#each visible as { item, place } (item.id)}
					<li class="flex h-9 items-center border-b hover:bg-accent/30 {peekSeq === item.sequence ? 'bg-accent/50' : ''}">
						<div class="w-64 shrink-0 truncate px-4 text-sm">
							<span class="text-xs text-muted-foreground">{item.identifier}</span> <span>{item.title}</span>
						</div>
						<div class="relative h-full flex-1">
							{#if todayPlace}<div class="absolute inset-y-0 w-px bg-primary/60" style="left:{todayPlace.left}%" aria-hidden="true"></div>{/if}
							<button
								class="absolute top-1.5 h-6 truncate rounded px-1.5 text-left text-xs hover:brightness-110 focus-visible:outline-2 {isOverdue(item) ? 'ring-2 ring-red-600' : ''} {place!.clippedStart ? 'rounded-l-none' : ''} {place!.clippedEnd ? 'rounded-r-none' : ''}"
								style="left:{place!.left}%; width:max(1.5rem, {place!.width}%); background:{colourOrFallback(stateOf(item.state_id)?.color)}; color:{textOn(colourOrFallback(stateOf(item.state_id)?.color))}"
								aria-label={label(item)}
								title={label(item)}
								data-seq={item.sequence}
								onclick={() => open(item)}
							>
								<span>{item.title}</span>
							</button>
						</div>
					</li>
				{:else}
					<li class="px-4 py-10 text-center text-sm text-muted-foreground">{m.tl_none()}</li>
				{/each}
			</ul>
			{#if undated.length}
				<section class="border-t px-4 py-3" aria-label={m.tl_undated({ count: undated.length })}>
					<h3 class="mb-1 text-xs font-medium text-muted-foreground">{m.tl_undated({ count: undated.length })}</h3>
					<ul class="flex flex-wrap gap-1">
						{#each undated as item (item.id)}
							<li><button class="rounded bg-muted/60 px-1.5 py-0.5 text-xs hover:bg-accent" onclick={() => open(item)}><span class="text-muted-foreground">{item.identifier}</span> {item.title}</button></li>
						{/each}
					</ul>
				</section>
			{/if}
		</div>
	</div>
</div>
