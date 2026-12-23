<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { errorText } from '#lib/errors';
	import { client, ok } from '#lib/api';
	import { session } from '#lib/session.svelte';
	import { Button } from '#lib/components/ui/button';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';

	type Entry = { id: string; actor_email: string; action: string; target_type: string; target_id: string; created_at: string };
	const slug = $derived(page.params.ws ?? '');
	const me = $derived(session.workspaces.find((w) => w.slug === slug));
	const canManage = $derived(me?.role === 'owner' || me?.role === 'admin');
	let entries = $state<Entry[]>([]);
	let next = $state<string | undefined>();
	let loading = $state(true);

	async function load(cursor?: string) {
		try {
			const r = await ok(client.GET('/api/v2/workspaces/{ws}/audit-log', { params: { path: { ws: slug }, query: { limit: 50, ...(cursor ? { cursor } : {}) } } }));
			entries = [...entries, ...(r.items as Entry[])];
			next = r.next_cursor;
		} catch (e) {
			toast.error(errorText(e, m.set_audit_error()));
		} finally {
			loading = false;
		}
	}
	onMount(() => {
		if (canManage) load();
		else loading = false;
	});
	const when = (iso: string) => new Date(iso).toLocaleString(getLocale(), { dateStyle: 'medium', timeStyle: 'short' });
</script>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-3xl space-y-4 px-6 py-8">
		<div>
			<h1 class="text-sm font-medium">{m.set_audit_title()}</h1>
			<p class="mt-1 text-xs text-muted-foreground">{canManage ? m.set_audit_hint() : m.set_admin_only()}</p>
		</div>
		{#if canManage}
			<ul class="divide-y rounded-lg border" data-testid="audit">
				{#each entries as e (e.id)}
					<li class="flex flex-wrap items-baseline gap-x-3 gap-y-1 px-4 py-2.5 text-sm">
						<code class="rounded bg-muted px-1.5 py-0.5 text-xs">{e.action}</code>
						<span class="text-muted-foreground">{m.set_audit_by({ who: e.actor_email || '—' })}</span>
						<span class="ml-auto text-xs text-muted-foreground">{when(e.created_at)}</span>
					</li>
				{:else}
					{#if !loading}<li class="px-4 py-10 text-center text-sm text-muted-foreground">{m.set_audit_none()}</li>{/if}
				{/each}
			</ul>
			{#if next}<Button variant="outline" onclick={() => load(next)}>{m.set_audit_more()}</Button>{/if}
		{/if}
	</div>
</div>

<svelte:head>
	<title>{m.set_audit()}</title>
</svelte:head>
