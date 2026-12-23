<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { toast } from 'svelte-sonner';

	let { slug, ref, canManage }: { slug: string; ref: string; canManage: boolean } = $props();
	const path = $derived({ ws: slug, ref });
	type Kind = '' | 'points' | 'sizes' | 'custom';
	let kind = $state<Kind>('');
	let labels = $state('');
	let error = $state('');
	let busy = $state(false);

	$effect(() => {
		let gone = false;
		ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/estimate', { params: { path } }))
			.then((r) => {
				if (gone) return;
				kind = r.kind as Kind;
				labels = r.kind === 'custom' ? r.points.map((p) => p.label).join(', ') : '';
			})
			.catch(() => undefined);
		return () => (gone = true);
	});

	async function save(e: Event) {
		e.preventDefault();
		if (busy) return;
		busy = true;
		error = '';
		try {
			const body = kind === 'custom' ? { kind, labels: labels.split(',').map((l) => l.trim()).filter(Boolean) } : { kind };
			await ok(client.PUT('/api/v2/workspaces/{ws}/projects/{ref}/estimate', { params: { path }, body }));
			toast.success(m.est_saved());
		} catch (err) {
			error = errorText(err, m.est_error());
		} finally {
			busy = false;
		}
	}
</script>

<section aria-labelledby="estimates" data-testid="estimates">
	<h2 id="estimates" class="mb-1 text-sm font-medium">{m.est_title()}</h2>
	<p class="mb-3 text-xs text-muted-foreground">{m.est_note()}</p>
	<form class="space-y-2" onsubmit={save}>
		<div class="flex flex-wrap items-center gap-2">
			<select class="h-8 rounded-md border bg-background px-2 text-sm" aria-label={m.est_kind()} disabled={!canManage} bind:value={kind}>
				<option value="">{m.est_kind_off()}</option>
				<option value="points">{m.est_kind_points()}</option>
				<option value="sizes">{m.est_kind_sizes()}</option>
				<option value="custom">{m.est_kind_custom()}</option>
			</select>
			{#if kind === 'custom'}
				<input class="h-8 min-w-64 flex-1 rounded-md border bg-background px-2 text-sm" aria-label={m.est_labels()} placeholder={m.est_labels()} disabled={!canManage} bind:value={labels} />
			{/if}
			{#if canManage}<button class="h-8 rounded-md border px-3 text-sm hover:bg-foreground/5 disabled:opacity-50" disabled={busy}>{m.est_save()}</button>{/if}
		</div>
		{#if canManage}<p class="text-xs text-muted-foreground">{m.est_warning()}</p>{/if}
		{#if error}<p class="text-xs text-destructive" role="alert">{error}</p>{/if}
	</form>
</section>
