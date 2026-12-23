<script lang="ts">
	import XIcon from '@lucide/svelte/icons/x';
	import { m } from '#lib/paraglide/messages.js';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { formatDuration, parseDuration } from '#lib/duration';
	import { toast } from 'svelte-sonner';
	import type { components } from '#lib/api/schema';

	type Worklog = components['schemas']['Worklog'];
	let { slug, ref, seq, canEdit }: { slug: string; ref: string; seq: number; canEdit: boolean } = $props();
	const path = $derived({ ws: slug, ref, seq });

	let logs = $state<Worklog[]>([]);
	let total = $state(0);
	let duration = $state('');
	let day = $state(new Date().toISOString().slice(0, 10));
	let note = $state('');
	let error = $state('');
	let busy = $state(false);

	async function load() {
		try {
			const r = await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/worklogs', { params: { path } }));
			logs = r.items;
			total = r.total_minutes;
		} catch {
			// the project has time tracking off, or it is not allowed: the section shows empty
		}
	}
	$effect(() => {
		void path;
		load();
	});

	async function add(e: Event) {
		e.preventDefault();
		const minutes = parseDuration(duration);
		if (minutes === null) {
			error = m.time_bad();
			return;
		}
		if (busy) return;
		busy = true;
		error = '';
		try {
			await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/worklogs', { params: { path }, body: { minutes, worked_on: day, note: note.trim() || undefined } }));
			duration = note = '';
			await load();
		} catch (err) {
			error = errorText(err, m.time_error());
		} finally {
			busy = false;
		}
	}
	async function remove(l: Worklog) {
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/worklogs/{id}', { params: { path: { ...path, id: l.id } } }));
			await load();
		} catch (err) {
			toast.error(errorText(err, m.time_error()));
		}
	}
</script>

<section class="space-y-2" aria-labelledby="x-time" data-testid="item-time">
	<div class="flex items-baseline justify-between">
		<h3 id="x-time" class="text-sm font-medium">{m.time_title()}</h3>
		<span class="text-xs text-muted-foreground" data-testid="time-total">{m.time_total({ total: formatDuration(total) })}</span>
	</div>
	{#if logs.length === 0}
		<p class="text-sm text-muted-foreground">{m.time_none()}</p>
	{:else}
		<ul class="divide-y rounded-md border text-sm">
			{#each logs as l (l.id)}
				<li class="flex items-center gap-2 px-3 py-1.5">
					<span class="w-14 shrink-0 font-medium tabular-nums">{formatDuration(l.minutes)}</span>
					<span class="min-w-0 flex-1 truncate text-muted-foreground">{l.person}{l.note ? ` · ${l.note}` : ''}</span>
					<time class="text-xs text-muted-foreground" datetime={l.worked_on}>{l.worked_on}</time>
					{#if canEdit}<button class="rounded px-1 text-xs text-muted-foreground hover:bg-foreground/5" aria-label={m.time_delete({ person: l.person })} onclick={() => remove(l)}><XIcon class="size-3.5" aria-hidden="true" /></button>{/if}
				</li>
			{/each}
		</ul>
	{/if}
	{#if canEdit}
		<form class="flex flex-wrap items-start gap-2" onsubmit={add}>
			<input class="h-8 w-24 rounded-md border bg-background px-2 text-sm" aria-label={m.time_duration()} placeholder={m.time_duration_ph()} bind:value={duration} aria-invalid={error ? true : undefined} />
			<input type="date" class="h-8 rounded-md border bg-background px-2 text-sm" aria-label={m.time_date()} bind:value={day} />
			<input class="h-8 min-w-32 flex-1 rounded-md border bg-background px-2 text-sm" aria-label={m.time_note_ph()} placeholder={m.time_note_ph()} maxlength="200" bind:value={note} />
			<button class="h-8 rounded-md border px-3 text-sm hover:bg-foreground/5 disabled:opacity-50" disabled={busy || !duration.trim()}>{m.time_log()}</button>
		</form>
		{#if error}<p class="text-xs text-destructive" role="alert">{error}</p>{/if}
	{/if}
</section>
