<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { errorText } from '#lib/errors';
	import { ApiError, client, ok } from '#lib/api';
	import { formatDate } from '#lib/priority';
	import type { Cycle, WorkItem } from '#lib/types';
	import { Button } from '#lib/components/ui/button';
	import { Input } from '#lib/components/ui/input';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { createForm } from '#lib/forms/form.svelte';
	import FieldError from '#lib/forms/field-error.svelte';
	import { newCycle } from '#lib/forms/schemas';

	const slug = $derived(page.params.ws ?? '');
	const ref = $derived(page.params.ref ?? '');
	const base = $derived(`/workspaces/${slug}/projects/${ref}`);

	let cycles = $state<Cycle[]>([]);
	let items = $state<Record<string, WorkItem[]>>({});
	let open = $state<string | null>(null);
	let form = $state({ name: '', start: '', end: '' });
	let error = $state('');
	let loading = $state(true);
	let auto = $state(false);

	const groups = [
		{ id: 'active', label: m.cycles_group_active() },
		{ id: 'upcoming', label: m.cycles_group_upcoming() },
		{ id: 'draft', label: m.cycles_group_draft() },
		{ id: 'completed', label: m.cycles_group_completed() }
	] as const;

	async function load() {
		try {
			const list = (await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/cycles', { params: { path: { ws: slug, ref } } }))).items;
			// The list has no progress; fetch it per cycle (a project has few).
			cycles = await Promise.all(list.map((c) => ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/cycles/{id}', { params: { path: { ws: slug, ref, id: c.id } } }))));
		} catch (e) {
			error = e instanceof ApiError && e.status === 422 ? m.cycles_off() : m.cycles_error_load();
		} finally {
			loading = false;
		}
	}
	onMount(() => {
		load();
		ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/cycle-settings', { params: { path: { ws: slug, ref } } }))
			.then((r) => (auto = r.auto_rollover))
			.catch(() => undefined);
	});
	async function setAuto(on: boolean) {
		try {
			auto = (await ok(client.PUT('/api/v2/workspaces/{ws}/projects/{ref}/cycle-settings', { params: { path: { ws: slug, ref } }, body: { auto_rollover: on } }))).auto_rollover;
			toast.success(m.cycles_rollover_saved());
		} catch (err) {
			auto = !on;
			toast.error(errorText(err, m.cycles_error_archive()));
		}
	}
	async function rollover(c: Cycle, to: string) {
		if (!to) return;
		try {
			const r = await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/cycles/{id}/rollover', { params: { path: { ws: slug, ref, id: c.id } }, body: { to_cycle_id: to } }));
			items = {};
			open = null;
			await load();
			toast.success(m.cycles_rolled({ count: r.moved }));
		} catch (err) {
			toast.error(errorText(err, m.cycles_error_archive()));
		}
	}
	const unfinished = (c: Cycle) => total(c) - (c.progress?.completed ?? 0) - (c.progress?.cancelled ?? 0);

	const f = createForm({
		schema: newCycle,
		values: () => ({ name: form.name, start_date: form.start, end_date: form.end }),
		fallback: m.cycles_error_create(),
		submit: async (v) => {
			await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/cycles', { params: { path: { ws: slug, ref } }, body: { name: v.name, ...(v.start_date && v.end_date ? { start_date: v.start_date, end_date: v.end_date } : {}) } }));
			form = { name: '', start: '', end: '' };
			await load();
		}
	});
	async function toggle(c: Cycle) {
		open = open === c.id ? null : c.id;
		if (open && !items[c.id]) items[c.id] = (await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/work-items', { params: { path: { ws: slug, ref }, query: { cycle: c.id } } }))).items;
	}
	async function archive(c: Cycle) {
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/cycles/{id}', { params: { path: { ws: slug, ref, id: c.id } } }));
			await load();
		} catch (err) {
			toast.error(errorText(err, m.cycles_error_archive()));
		}
	}
	const total = (c: Cycle) => Object.values(c.progress ?? {}).reduce((a, b) => a + b, 0);
	const pct = (c: Cycle) => (total(c) ? Math.round(((c.progress?.completed ?? 0) / total(c)) * 100) : 0);
</script>

<div class="flex h-full flex-col">
	<div class="flex-1 overflow-y-auto">
		{#if error}
			<p class="p-6 text-sm" role="alert">{error}</p>
		{:else}
			<div class="mx-auto max-w-3xl space-y-8 px-6 py-8">
				<form class="flex flex-wrap items-center gap-2" onsubmit={f.submit} novalidate>
					<Input class="w-56" {...f.field('name')} placeholder={m.cycles_placeholder()} aria-label={m.cycles_name_label()} bind:value={form.name} />
					<input type="date" class="h-9 rounded-md border bg-background px-2 text-sm" {...f.field('start_date')} aria-label={m.cycles_start()} bind:value={form.start} />
					<input type="date" class="h-9 rounded-md border bg-background px-2 text-sm" {...f.field('end_date')} aria-label={m.cycles_end()} bind:value={form.end} />
					<Button type="submit" aria-busy={f.busy} disabled={f.busy}>{m.cycles_add()}</Button>
					<div class="basis-full">
						<FieldError name="name" error={f.errors.name} />
						<FieldError name="start_date" error={f.errors.start_date} />
						<FieldError name="end_date" error={f.errors.end_date} />
						{#if f.formError && Object.keys(f.errors).length === 0}<p class="text-sm text-destructive" role="alert">{f.formError}</p>{/if}
					</div>
				</form>
				<label class="flex items-center gap-2 text-sm">
					<input type="checkbox" role="switch" checked={auto} onchange={(e) => setAuto(e.currentTarget.checked)} />
					{m.cycles_auto_rollover()}
				</label>
				{#each groups as g (g.id)}
					{@const list = cycles.filter((c) => c.status === g.id)}
					{#if list.length}
						<section aria-label={g.label}>
							<h2 class="mb-2 text-xs font-medium uppercase text-muted-foreground">{g.label}</h2>
							<ul class="divide-y rounded-lg border">
								{#each list as c (c.id)}
									<li>
										<div class="flex items-center gap-3 px-4 py-3 text-sm">
											<button class="min-w-0 flex-1 text-left" onclick={() => toggle(c)} aria-expanded={open === c.id}>
												<span class="font-medium">{c.name}</span>
												<span class="ml-2 text-xs text-muted-foreground">{c.start_date ? `${formatDate(c.start_date)} – ${formatDate(c.end_date)}` : m.cycles_no_dates()}</span>
											</button>
											<span class="w-28" aria-label={m.progress_done({ percent: pct(c) })}><span class="block h-1.5 overflow-hidden rounded bg-muted"><span class="block h-full bg-green-500" style="width:{pct(c)}%"></span></span></span>
											<span class="w-16 text-right text-xs text-muted-foreground">{c.progress?.completed ?? 0}/{total(c)}</span>
											{#if unfinished(c) > 0 && cycles.some((o) => o.id !== c.id && o.status !== 'completed')}
												<select class="h-8 w-36 rounded-md border bg-background px-1 text-xs" aria-label={m.cycles_rollover_to({ name: c.name })} onchange={(e) => { const v = e.currentTarget.value; e.currentTarget.value = ''; rollover(c, v); }}>
													<option value="">{m.cycles_rollover()}</option>
													{#each cycles.filter((o) => o.id !== c.id && o.status !== 'completed') as o (o.id)}<option value={o.id}>{o.name}</option>{/each}
												</select>
											{/if}
											{#if g.id === 'completed'}<button class="text-xs text-muted-foreground hover:text-destructive" onclick={() => archive(c)}>{m.cycles_archive()}</button>{/if}
										</div>
										{#if open === c.id}
											<ul class="border-t bg-muted/20 px-4 py-2 text-sm">
												{#each items[c.id] ?? [] as w (w.id)}
													<li class="py-1"><a class="hover:underline" href="/app/{slug}/projects/{ref}/work-items?peek={w.sequence}"><span class="text-xs text-muted-foreground">{w.identifier}</span> {w.title}</a></li>
												{:else}
													<li class="py-1 text-muted-foreground">{m.cycles_no_items()}</li>
												{/each}
											</ul>
										{/if}
									</li>
								{/each}
							</ul>
						</section>
					{/if}
				{/each}
				{#if !loading && !cycles.length}
					<div class="flex flex-col items-center gap-3 py-6 text-center text-sm text-muted-foreground">
						<p>{m.cycles_none()}</p>
						<Button variant="outline" onclick={() => document.querySelector<HTMLInputElement>(`input[aria-label="${m.cycles_name_label()}"]`)?.focus()}>{m.cycles_first()}</Button>
					</div>
				{/if}
			</div>
		{/if}
	</div>
</div>

<svelte:head>
	<title>{m.title_cycles()}</title>
</svelte:head>
