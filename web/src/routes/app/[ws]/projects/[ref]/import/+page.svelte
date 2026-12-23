<script lang="ts">
	import { confirmDialog } from '#lib/confirm.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { toast } from 'svelte-sonner';
	import type { components } from '#lib/api/schema';

	type Preview = components['schemas']['ImportPreview'];
	type Record = components['schemas']['ImportRecord'];
	const slug = $derived(page.params.ws ?? '');
	const ref = $derived(page.params.ref ?? '');
	const formats = ['csv', 'jira', 'plane'] as const;
	const formatLabel = (f: string) => ({ csv: m.imp_f_csv(), jira: m.imp_f_jira(), plane: m.imp_f_plane() })[f] ?? f;

	let format = $state<(typeof formats)[number]>('csv');
	let content = $state('');
	let preview = $state<Preview | null>(null);
	let outcome = $state<components['schemas']['ImportOutcome'] | null>(null);
	let history = $state<Record[]>([]);
	let error = $state('');
	let busy = $state(false);

	const path = (id: string) => ({ params: { path: { ws: slug, ref, id } } });
	async function loadHistory() {
		try {
			history = (await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/imports', { params: { path: { ws: slug, ref } } }))).items;
		} catch {
			history = [];
		}
	}
	$effect(() => {
		void slug;
		void ref;
		loadHistory();
	});
	async function pick(e: Event) {
		const f = (e.currentTarget as HTMLInputElement).files?.[0];
		if (f) {
			content = await f.text();
			preview = outcome = null;
		}
	}
	async function check(e: Event) {
		e.preventDefault();
		error = '';
		outcome = null;
		busy = true;
		try {
			preview = await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/imports/preview', { params: { path: { ws: slug, ref } }, body: { format, content } }));
		} catch (err) {
			preview = null;
			error = errorText(err, m.imp_error());
		} finally {
			busy = false;
		}
	}
	async function run() {
		error = '';
		busy = true;
		try {
			outcome = await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/imports', { params: { path: { ws: slug, ref } }, body: { format, content } }));
			preview = null;
			content = '';
			await loadHistory();
		} catch (err) {
			error = errorText(err, m.imp_error());
		} finally {
			busy = false;
		}
	}
	async function undo(r: Record) {
		if (!(await confirmDialog({ title: m.imp_confirm_undo(), action: m.confirm_undo() }))) return;
		try {
			await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/imports/{id}/undo', path(r.id)));
			toast.success(m.imp_undo_done());
			await loadHistory();
		} catch (err) {
			toast.error(errorText(err, m.imp_error()));
		}
	}
</script>

<svelte:head><title>{m.imp_title()}</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-4xl space-y-5 p-6">
		<a class="text-sm text-muted-foreground hover:underline" href="/app/{slug}/projects/{ref}/settings">{m.imp_back()}</a>
		<div>
			<h1 class="text-lg font-semibold">{m.imp_title()}</h1>
			<p class="mt-1 text-sm text-muted-foreground">{m.imp_hint()}</p>
		</div>

		<form class="space-y-3 rounded-lg border p-3 text-sm" onsubmit={check} aria-label={m.imp_title()}>
			<div class="flex flex-wrap items-end gap-3">
				<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.imp_format()}</span>
					<select class="h-9 rounded-md border bg-background px-2" bind:value={format} onchange={() => (preview = null)}>{#each formats as f}<option value={f}>{formatLabel(f)}</option>{/each}</select></label>
				<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.imp_file()}</span><input type="file" accept=".csv,text/csv,text/plain" onchange={pick} /></label>
			</div>
			<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.imp_or_paste()}</span>
				<textarea class="min-h-32 rounded-md border bg-background p-2 font-mono text-xs" bind:value={content} oninput={() => (preview = outcome = null)}></textarea></label>
			{#if format === 'csv'}<p class="text-xs text-muted-foreground">{m.imp_columns_hint()}</p>{/if}
			<button class="h-9 rounded-md bg-primary px-3 font-medium text-primary-foreground disabled:opacity-60" disabled={busy || !content.trim()}>{m.imp_preview()}</button>
			{#if error}<p role="alert" class="text-destructive">{error}</p>{/if}
		</form>

		{#if preview}
			<section class="space-y-3" data-testid="import-preview">
				<p class="text-sm font-medium">{m.imp_total({ valid: preview.valid, total: preview.total })}{#if preview.invalid} · <span class="text-destructive">{m.imp_problems({ count: preview.invalid })}</span>{/if}</p>
				<div class="overflow-x-auto rounded-lg border">
					<table class="w-full text-left text-xs">
						<thead><tr class="border-b bg-muted/40"><th class="px-3 py-2 font-medium">{m.imp_col_line()}</th><th class="px-3 py-2 font-medium">{m.imp_col_title()}</th><th class="px-3 py-2 font-medium">{m.imp_col_state()}</th><th class="px-3 py-2 font-medium">{m.imp_col_priority()}</th><th class="px-3 py-2 font-medium">{m.imp_col_notes()}</th></tr></thead>
						<tbody>
							{#each preview.rows as r (r.line)}
								<tr class="border-b last:border-0 align-top">
									<td class="px-3 py-1.5 tabular-nums">{r.line}</td>
									<td class="px-3 py-1.5">{r.title}</td>
									<td class="px-3 py-1.5">{r.state}</td>
									<td class="px-3 py-1.5">{r.priority}</td>
									<td class="px-3 py-1.5">{#each r.problems as p}<span class="block text-destructive">{p}</span>{/each}{#each r.warnings as w}<span class="block text-muted-foreground">{w}</span>{/each}</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
				{#if preview.valid > 0}<button class="h-9 rounded-md bg-primary px-3 text-sm font-medium text-primary-foreground disabled:opacity-60" disabled={busy} onclick={run}>{m.imp_run({ count: preview.valid })}</button>{/if}
			</section>
		{/if}

		{#if outcome}
			<div role="status" class="space-y-1 rounded-lg border border-primary/40 bg-primary/5 p-3 text-sm" data-testid="import-outcome">
				<p class="font-medium">{m.imp_done({ created: outcome.created, skipped: outcome.skipped })}</p>
				{#each outcome.problems as p}<p class="text-xs text-muted-foreground">{p}</p>{/each}
			</div>
		{/if}

		<section class="space-y-2">
			<h2 class="text-sm font-medium">{m.imp_history()}</h2>
			{#if history.length === 0}
				<p class="text-sm text-muted-foreground">{m.imp_none()}</p>
			{:else}
				<ul class="divide-y rounded-lg border text-sm" data-testid="import-history">
					{#each history as r (r.id)}
						<li class="flex flex-wrap items-center gap-3 px-3 py-2">
							<span class="font-medium">{formatLabel(r.format)}</span>
							<span class="text-muted-foreground">{m.imp_created({ created: r.created })}</span>
							<span class="ml-auto text-xs text-muted-foreground">{new Date(r.created_at).toLocaleString()}</span>
							{#if r.status === 'undone'}<span class="text-xs text-muted-foreground">{m.imp_undone()}</span>{:else}<button class="rounded-md border px-2.5 py-1 hover:bg-foreground/[.04]" onclick={() => undo(r)}>{m.imp_undo()}</button>{/if}
						</li>
					{/each}
				</ul>
			{/if}
		</section>
	</div>
</div>
