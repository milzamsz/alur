<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import type { components } from '#lib/api/schema';

	type Result = components['schemas']['AnalyticsResult'];
	let { result, kind = 'bar', label = '' }: { result: Result; kind?: 'bar' | 'line' | 'donut' | 'number'; label?: string } = $props();

	const W = 640;
	const H = 260;
	const pad = { l: 44, r: 12, t: 12, b: 34 };
	const color = (i: number) => `var(--series-${(i % 8) + 1})`;
	const fmt = (v: number) => (Number.isInteger(v) ? String(v) : String(Math.round(v * 100) / 100));
	const unit = $derived(result.unit === 'days' ? m.chart_days() : result.unit === 'points' ? m.chart_points() : '');
	const withUnit = (v: number) => (unit ? `${fmt(v)} ${unit}` : fmt(v));

	// A segmented result stacks its series; otherwise there is one series, the rows themselves.
	const series = $derived(result.series && result.series.length > 0 ? result.series : [{ key: '', label: label || result.measure }]);
	const segmented = $derived(!!result.series && result.series.length > 0);
	const value = (r: Result['rows'][number], s: { key: string }) => (segmented ? (r.cells?.[s.key] ?? 0) : r.value);
	const total = (r: Result['rows'][number]) => series.reduce((n, s) => n + value(r, s), 0);
	const rows = $derived(result.rows);
	const stacked = $derived(segmented && result.unit !== 'days');
	const top = $derived.by(() => {
		const m = Math.max(0, ...rows.map((r) => (stacked ? total(r) : Math.max(0, ...series.map((s) => value(r, s))))));
		// round up to a tidy number so the grid lines are readable
		if (m <= 0) return 1;
		const p = 10 ** Math.floor(Math.log10(m));
		return Math.ceil(m / p) * p;
	});
	const ticks = $derived([0, 1, 2, 3, 4].map((i) => (top * i) / 4));
	const plotW = W - pad.l - pad.r;
	const plotH = H - pad.t - pad.b;
	const y = (v: number) => pad.t + plotH - (v / top) * plotH;
	const step = $derived(rows.length ? plotW / rows.length : plotW);
	const x = (i: number) => pad.l + step * i + step / 2;
	// show about 8 labels on the x axis
	const every = $derived(Math.max(1, Math.ceil(rows.length / 8)));
	const short = (s: string) => (s.length > 12 ? s.slice(0, 11) + '…' : s);

	// A donut shows the biggest slices and folds the rest into one.
	const slices = $derived.by(() => {
		const sorted = [...rows].filter((r) => r.value > 0).sort((a, b) => b.value - a.value);
		const head = sorted.slice(0, 7).map((r) => ({ label: r.label, value: r.value }));
		const rest = sorted.slice(7).reduce((n, r) => n + r.value, 0);
		return rest > 0 ? [...head, { label: m.chart_other(), value: rest }] : head;
	});
	const sum = $derived(slices.reduce((n, s) => n + s.value, 0));
	const arcs = $derived.by(() => {
		let a = -Math.PI / 2;
		return slices.map((s, i) => {
			const span = sum ? (s.value / sum) * Math.PI * 2 : 0;
			const r1 = 90;
			const r0 = 56;
			const end = a + Math.min(span, Math.PI * 2 - 0.0001);
			const p = (r: number, t: number) => `${(130 + r * Math.cos(t)).toFixed(2)} ${(105 + r * Math.sin(t)).toFixed(2)}`;
			const big = span > Math.PI ? 1 : 0;
			const d = `M ${p(r1, a)} A ${r1} ${r1} 0 ${big} 1 ${p(r1, end)} L ${p(r0, end)} A ${r0} ${r0} 0 ${big} 0 ${p(r0, a)} Z`;
			a += span;
			return { d, i, ...s };
		});
	});
	let hover = $state<string>('');
</script>

<figure class="space-y-2" aria-label={label}>
	{#if rows.length === 0}
		<p class="py-8 text-center text-sm text-muted-foreground">{m.chart_empty()}</p>
	{:else if kind === 'number'}
		<p class="text-4xl font-semibold tabular-nums" data-testid="chart-number">{withUnit(result.total)}</p>
	{:else if kind === 'donut'}
		<div class="flex flex-wrap items-center gap-6">
			<svg viewBox="0 0 260 210" class="h-44 w-auto" role="img" aria-label={label}>
				{#each arcs as a (a.i)}
					<path d={a.d} fill={color(a.i)} stroke="var(--card)" stroke-width="2" opacity={hover && hover !== a.label ? 0.45 : 1} onmouseenter={() => (hover = a.label)} onmouseleave={() => (hover = '')} role="presentation"><title>{a.label}: {withUnit(a.value)}</title></path>
				{/each}
				<text x="130" y="110" text-anchor="middle" class="fill-foreground text-lg font-semibold">{fmt(sum)}</text>
			</svg>
			<ul class="space-y-1 text-sm">
				{#each slices as s, i (s.label)}
					<li class="flex items-center gap-2"><span class="size-2.5 rounded-sm" style="background:{color(i)}"></span>{s.label}<span class="ml-1 text-muted-foreground tabular-nums">{withUnit(s.value)}</span></li>
				{/each}
			</ul>
		</div>
	{:else}
		<svg viewBox="0 0 {W} {H}" class="w-full" role="img" aria-label={label}>
			{#each ticks as t (t)}
				<line x1={pad.l} x2={W - pad.r} y1={y(t)} y2={y(t)} stroke="currentColor" class="text-border" stroke-width="1" />
				<text x={pad.l - 6} y={y(t) + 4} text-anchor="end" class="fill-muted-foreground text-[11px]">{fmt(t)}</text>
			{/each}
			{#if kind === 'line'}
				{#each series as s, si (s.key)}
					<polyline fill="none" stroke={color(si)} stroke-width="2" stroke-linejoin="round" points={rows.map((r, i) => `${x(i)},${y(value(r, s))}`).join(' ')} />
					{#each rows as r, i (r.key)}
						<circle cx={x(i)} cy={y(value(r, s))} r="4" fill={color(si)} stroke="var(--card)" stroke-width="2"><title>{r.label}{segmented ? ` · ${s.label}` : ''}: {withUnit(value(r, s))}</title></circle>
					{/each}
				{/each}
			{:else}
				{#each rows as r, i (r.key)}
					{@const n = stacked ? 1 : series.length}
					{@const bw = Math.max(4, Math.min(48, (step - 8) / n))}
					{#if stacked}
						{#each series as s, si (s.key)}
							{@const below = series.slice(0, si).reduce((acc, p) => acc + value(r, p), 0)}
							{#if value(r, s) > 0}
								<rect x={x(i) - bw / 2} y={y(below + value(r, s))} width={bw} height={Math.max(0, y(below) - y(below + value(r, s)) - 2)} fill={color(si)} rx={si === series.length - 1 ? 3 : 0}><title>{r.label} · {s.label}: {withUnit(value(r, s))}</title></rect>
							{/if}
						{/each}
					{:else}
						{#each series as s, si (s.key)}
							<rect x={x(i) - (bw * n) / 2 + si * bw} y={y(value(r, s))} width={Math.max(2, bw - 2)} height={Math.max(0, y(0) - y(value(r, s)))} fill={color(si)} rx="3"><title>{r.label}{segmented ? ` · ${s.label}` : ''}: {withUnit(value(r, s))}</title></rect>
						{/each}
					{/if}
				{/each}
			{/if}
			{#each rows as r, i (r.key)}
				{#if i % every === 0}<text x={x(i)} y={H - 12} text-anchor="middle" class="fill-muted-foreground text-[11px]">{short(r.label)}</text>{/if}
			{/each}
		</svg>
		{#if segmented}
			<ul class="flex flex-wrap gap-x-4 gap-y-1 text-xs">
				{#each series as s, si (s.key)}<li class="flex items-center gap-1.5"><span class="size-2.5 rounded-sm" style="background:{color(si)}"></span>{s.label}</li>{/each}
			</ul>
		{/if}
	{/if}
	{#if rows.length > 0 && kind !== 'number'}
		<details class="text-sm">
			<summary class="cursor-pointer text-xs text-muted-foreground">{m.chart_table()}</summary>
			<table class="mt-2 w-full text-left text-xs">
				<thead><tr><th class="py-1 pr-3 font-medium"></th>{#each series as s (s.key)}<th class="py-1 pr-3 text-right font-medium">{s.label}</th>{/each}</tr></thead>
				<tbody>
					{#each rows as r (r.key)}
						<tr class="border-t"><th class="py-1 pr-3 font-normal">{r.label}</th>{#each series as s (s.key)}<td class="py-1 pr-3 text-right tabular-nums">{withUnit(value(r, s))}</td>{/each}</tr>
					{/each}
				</tbody>
			</table>
		</details>
	{/if}
</figure>
