<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { isOverdue } from '#lib/priority';
	import type { WorkItem } from '#lib/types';
	import { addDays, addMonths, calendarDay, monthGrid, monthOf } from './dates';
	import ChevronLeft from '@lucide/svelte/icons/chevron-left';
	import ChevronRight from '@lucide/svelte/icons/chevron-right';

	let { items, open, peekSeq = 0 }: { items: WorkItem[]; open: (item: WorkItem) => void; peekSeq?: number } = $props();

	const today = new Date().toISOString().slice(0, 10);
	// the month on show; it opens on the current one
	let cursor = $state(`${today.slice(0, 7)}-01`);
	const weeks = $derived(monthGrid(cursor));
	const perDay = $derived.by(() => {
		const out = new Map<string, WorkItem[]>();
		for (const i of items) {
			const d = calendarDay(i);
			if (d) out.set(d, [...(out.get(d) ?? []), i]);
		}
		return out;
	});
	const undated = $derived(items.filter((i) => !calendarDay(i)));
	const inMonth = $derived(items.filter((i) => calendarDay(i)?.startsWith(monthOf(cursor))).length);
	const MAX = 3;
	let expanded = $state<string | null>(null);

	const month = $derived(new Intl.DateTimeFormat(getLocale(), { month: 'long', year: 'numeric', timeZone: 'UTC' }).format(new Date(cursor + 'T00:00:00Z')));
	const weekdays = $derived(Array.from({ length: 7 }, (_, i) => new Intl.DateTimeFormat(getLocale(), { weekday: 'short', timeZone: 'UTC' }).format(new Date(addDays(weeks[0][0], i) + 'T00:00:00Z'))));
	const dayLabel = (d: string) => new Intl.DateTimeFormat(getLocale(), { weekday: 'long', month: 'long', day: 'numeric', timeZone: 'UTC' }).format(new Date(d + 'T00:00:00Z'));
</script>

<div class="flex min-h-0 flex-1 flex-col" data-testid="calendar">
	<div class="flex items-center gap-2 border-b px-4 py-2">
		<button class="rounded p-1.5 hover:bg-accent" aria-label={m.cal_prev()} onclick={() => (cursor = addMonths(cursor, -1))}><ChevronLeft class="size-4" /></button>
		<h2 class="min-w-40 text-center text-sm font-medium" aria-live="polite" data-testid="calendar-month">{month}</h2>
		<button class="rounded p-1.5 hover:bg-accent" aria-label={m.cal_next()} onclick={() => (cursor = addMonths(cursor, 1))}><ChevronRight class="size-4" /></button>
		<button class="rounded border px-2 py-1 text-xs hover:bg-accent" onclick={() => (cursor = `${today.slice(0, 7)}-01`)}>{m.cal_today()}</button>
		<span class="ml-auto text-xs text-muted-foreground">{m.cal_in_month({ count: inMonth })}</span>
	</div>
	<div class="flex-1 overflow-auto">
		<table class="w-full min-w-[44rem] table-fixed border-collapse text-sm">
			<thead class="text-left text-xs text-muted-foreground">
				<tr>{#each weekdays as w (w)}<th scope="col" class="border-b px-2 py-1.5 font-medium">{w}</th>{/each}</tr>
			</thead>
			<tbody>
				{#each weeks as week (week[0])}
					<tr>
						{#each week as day (day)}
							{@const list = perDay.get(day) ?? []}
							{@const all = expanded === day}
							<td class="h-28 border align-top p-1 {monthOf(day) === monthOf(cursor) ? '' : 'bg-muted/30 text-muted-foreground'}" data-day={day}>
								<div class="mb-1 flex items-center justify-between">
									<time datetime={day} aria-label={dayLabel(day)} class="inline-flex size-6 items-center justify-center rounded-full text-xs {day === today ? 'bg-primary text-primary-foreground' : ''}">{Number(day.slice(8))}</time>
								</div>
								<ul class="space-y-0.5">
									{#each all ? list : list.slice(0, MAX) as item (item.id)}
										<li>
											<button class="w-full truncate rounded px-1.5 py-0.5 text-left text-xs hover:bg-accent {peekSeq === item.sequence ? 'bg-accent' : 'bg-muted/60'} {isOverdue(item) ? 'text-red-700 dark:text-red-400' : ''}" onclick={() => open(item)}>
												<span class="text-muted-foreground">{item.identifier}</span> {item.title}
											</button>
										</li>
									{/each}
								</ul>
								{#if list.length > MAX}
									<button class="mt-0.5 px-1.5 text-xs text-muted-foreground underline" aria-expanded={all} onclick={() => (expanded = all ? null : day)}>
										{all ? m.cal_less() : m.cal_more({ count: list.length - MAX })}
									</button>
								{/if}
							</td>
						{/each}
					</tr>
				{/each}
			</tbody>
		</table>
		{#if undated.length}
			<section class="border-t px-4 py-3" aria-label={m.cal_undated({ count: undated.length })}>
				<h3 class="mb-1 text-xs font-medium text-muted-foreground">{m.cal_undated({ count: undated.length })}</h3>
				<ul class="flex flex-wrap gap-1">
					{#each undated as item (item.id)}
						<li><button class="rounded bg-muted/60 px-1.5 py-0.5 text-xs hover:bg-accent" onclick={() => open(item)}><span class="text-muted-foreground">{item.identifier}</span> {item.title}</button></li>
					{/each}
				</ul>
			</section>
		{/if}
	</div>
</div>
