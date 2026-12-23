<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { toast } from 'svelte-sonner';
	import { Button } from '#lib/components/ui/button';
	import type { components } from '#lib/api/schema';

	type Status = components['schemas']['ProjectPublication'];
	// Publishes the project as a read-only page for anyone with the link. Project admins only; the workspace must allow it.
	let { slug, ref }: { slug: string; ref: string } = $props();
	let status = $state<Status | null>(null);
	let busy = $state(false);
	const address = $derived(status?.token && typeof location !== 'undefined' ? `${location.origin}/p/${status.token}` : '');

	$effect(() => {
		void slug;
		void ref;
		ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/publication', { params: { path: { ws: slug, ref } } }))
			.then((s) => (status = s))
			.catch(() => (status = null));
	});

	async function change(run: () => Promise<Status>, done: string) {
		busy = true;
		try {
			status = await run();
			toast.success(done);
		} catch (e) {
			toast.error(errorText(e, m.pub_error()));
		} finally {
			busy = false;
		}
	}
	const publish = (rotate: boolean) => change(() => ok(client.PUT('/api/v2/workspaces/{ws}/projects/{ref}/publication', { params: { path: { ws: slug, ref } }, body: { rotate } })), rotate ? m.pub_replaced() : m.pub_published());
	const unpublish = () => change(() => ok(client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/publication', { params: { path: { ws: slug, ref } } })), m.pub_taken_down());
	async function copy() {
		try {
			await navigator.clipboard.writeText(address);
			toast.success(m.pub_copied());
		} catch {
			/* the address is on screen to copy by hand */
		}
	}
</script>

{#if status}
	<section aria-labelledby="publish" data-testid="publish" class="text-sm">
		<h2 id="publish" class="mb-1 text-sm font-medium">{m.pub_title()}</h2>
		<p class="mb-3 text-xs text-muted-foreground">{m.pub_hint()}</p>
		{#if !status.allowed}
			<p class="text-xs text-muted-foreground">{m.pub_not_allowed()}</p>
		{:else if status.published}
			<div class="flex flex-wrap items-center gap-2">
				<input class="h-9 min-w-0 flex-1 rounded-md border bg-muted/40 px-3 text-xs" readonly value={address} aria-label={m.pub_address()} data-testid="publish-address" />
				<Button size="sm" variant="outline" onclick={copy}>{m.pub_copy()}</Button>
				<Button size="sm" variant="outline" disabled={busy} onclick={() => publish(true)}>{m.pub_replace()}</Button>
				<Button size="sm" variant="outline" disabled={busy} onclick={unpublish}>{m.pub_take_down()}</Button>
			</div>
		{:else}
			<Button size="sm" disabled={busy} onclick={() => publish(false)}>{m.pub_publish()}</Button>
		{/if}
	</section>
{/if}
