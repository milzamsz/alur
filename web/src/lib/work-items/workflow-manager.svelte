<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { toast } from 'svelte-sonner';

	let { slug, ref, canManage }: { slug: string; ref: string; canManage: boolean } = $props();
	const path = $derived({ ws: slug, ref });

	let states = $state<{ id: string; name: string }[]>([]);
	let enabled = $state(false);
	// "from|to" -> '' (not allowed), 'anyone' or 'admins'
	let cells = $state<Record<string, string>>({});
	let error = $state('');
	let busy = $state(false);

	$effect(() => {
		let gone = false;
		Promise.all([
			ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/states', { params: { path } })),
			ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/workflow', { params: { path } }))
		])
			.then(([s, w]) => {
				if (gone) return;
				states = s.items;
				enabled = w.enabled;
				cells = Object.fromEntries(w.rules.map((r) => [`${r.from_state_id}|${r.to_state_id}`, r.admins_only ? 'admins' : 'anyone']));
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
			const rules = Object.entries(cells)
				.filter(([, v]) => v)
				.map(([k, v]) => ({ from_state_id: k.split('|')[0], to_state_id: k.split('|')[1], admins_only: v === 'admins' }));
			await ok(client.PUT('/api/v2/workspaces/{ws}/projects/{ref}/workflow', { params: { path }, body: { enabled, rules } }));
			toast.success(m.wf_saved());
		} catch (err) {
			error = errorText(err, m.wf_error());
		} finally {
			busy = false;
		}
	}
</script>

<section aria-labelledby="workflow" data-testid="workflow">
	<h2 id="workflow" class="mb-1 text-sm font-medium">{m.wf_title()}</h2>
	<p class="mb-3 text-xs text-muted-foreground">{m.wf_note()}</p>
	<form class="space-y-3" onsubmit={save}>
		<label class="flex items-center gap-2 text-sm"><input type="checkbox" disabled={!canManage} bind:checked={enabled} /> {m.wf_enable()}</label>
		{#if enabled}
			<div class="overflow-x-auto rounded-lg border">
				<table class="w-full text-xs">
					<thead>
						<tr class="bg-muted/50 text-left text-muted-foreground">
							<th class="px-3 py-2 font-medium">{m.wf_from()} \ {m.wf_to()}</th>
							{#each states as to (to.id)}<th class="px-2 py-2 font-medium">{to.name}</th>{/each}
						</tr>
					</thead>
					<tbody>
						{#each states as from (from.id)}
							<tr class="border-t">
								<th class="px-3 py-1.5 text-left font-medium">{from.name}</th>
								{#each states as to (to.id)}
									<td class="px-1.5 py-1">
										{#if from.id !== to.id}
											<select class="h-7 w-full rounded border bg-background px-1" aria-label={m.wf_cell({ from: from.name, to: to.name })} disabled={!canManage} bind:value={cells[`${from.id}|${to.id}`]}>
												<option value="">{m.wf_none()}</option>
												<option value="anyone">{m.wf_anyone()}</option>
												<option value="admins">{m.wf_admins()}</option>
											</select>
										{/if}
									</td>
								{/each}
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
		{#if canManage}
			<div class="flex items-center gap-3">
				<button class="h-8 rounded-md border px-3 text-sm hover:bg-foreground/5 disabled:opacity-50" disabled={busy}>{m.wf_save()}</button>
				{#if error}<p class="text-xs text-destructive" role="alert">{error}</p>{/if}
			</div>
		{/if}
	</form>
</section>
