<script lang="ts">
	import XIcon from '@lucide/svelte/icons/x';
	import { m } from '#lib/paraglide/messages.js';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { toast } from 'svelte-sonner';
	import { Button } from '#lib/components/ui/button';
	import * as Dialog from '#lib/components/ui/dialog';
	import type { components } from '#lib/api/schema';

	type Sharing = components['schemas']['PageSharing'];
	type Person = { user_id: string; name: string; email: string; role: 'view' | 'edit' };

	// Locks a page or shares it with chosen people. Anyone who may read the page sees how it is shared; its managers
	// (the author, the workspace owners and admins) can change it.
	let { slug, page, open = $bindable(false), onchange }: { slug: string; page: string; open: boolean; onchange?: (s: Sharing) => void } = $props();

	let info = $state<Sharing | null>(null);
	let locked = $state(false);
	let restricted = $state(false);
	let people = $state<Person[]>([]);
	let everyone = $state<{ user_id: string; name: string; email: string; role: string }[]>([]);
	let pick = $state('');
	let busy = $state(false);

	$effect(() => {
		if (!open) return;
		info = null;
		ok(client.GET('/api/v2/workspaces/{ws}/pages/{id}/sharing', { params: { path: { ws: slug, id: page } } }))
			.then((s) => {
				info = s;
				locked = s.locked;
				restricted = s.restricted;
				people = s.members.map((x) => ({ ...x, role: x.role as 'view' | 'edit' }));
				if (s.can_manage) ok(client.GET('/api/v2/workspaces/{ws}/members', { params: { path: { ws: slug } } })).then((r) => (everyone = r.items)).catch(() => undefined);
			})
			.catch((e) => toast.error(errorText(e, m.share_error())));
	});

	const candidates = $derived(everyone.filter((x) => x.role !== 'guest' && !people.some((p) => p.user_id === x.user_id)));

	function add() {
		const x = everyone.find((e) => e.user_id === pick);
		if (x) people = [...people, { user_id: x.user_id, name: x.name, email: x.email, role: 'view' }];
		pick = '';
	}

	async function save() {
		busy = true;
		try {
			const s = await ok(client.PUT('/api/v2/workspaces/{ws}/pages/{id}/sharing', { params: { path: { ws: slug, id: page } }, body: { locked, restricted, members: people.map((p) => ({ user_id: p.user_id, role: p.role })) } }));
			info = s;
			onchange?.(s);
			toast.success(m.share_saved());
			open = false;
		} catch (e) {
			toast.error(errorText(e, m.share_error()));
		} finally {
			busy = false;
		}
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="max-w-lg" data-testid="share-dialog">
		<Dialog.Header><Dialog.Title>{m.share_title()}</Dialog.Title></Dialog.Header>
		{#if !info}
			<p class="text-sm text-muted-foreground">{m.share_loading()}</p>
		{:else if !info.can_manage}
			<ul class="space-y-1 text-sm">
				<li>{info.locked ? m.share_is_locked() : m.share_not_locked()}</li>
				<li>{info.restricted ? m.share_is_restricted() : m.share_not_restricted()}</li>
				<li>{info.can_edit ? m.share_you_edit() : m.share_you_read()}</li>
			</ul>
		{:else}
			<div class="space-y-4 text-sm">
				<label class="flex items-start gap-3"><input type="checkbox" class="mt-1 size-4" bind:checked={locked} /><span><span class="font-medium">{m.share_lock()}</span><br /><span class="text-xs text-muted-foreground">{m.share_lock_hint()}</span></span></label>
				<label class="flex items-start gap-3"><input type="checkbox" class="mt-1 size-4" bind:checked={restricted} /><span><span class="font-medium">{m.share_restrict()}</span><br /><span class="text-xs text-muted-foreground">{m.share_restrict_hint()}</span></span></label>
				{#if restricted}
					<div class="space-y-2" data-testid="share-people">
						<ul class="space-y-1.5">
							{#each people as p (p.user_id)}
								<li class="flex items-center gap-2">
									<span class="min-w-0 flex-1 truncate" title={p.email}>{p.name || p.email}</span>
									<select class="h-8 rounded-md border bg-background px-2 text-xs" aria-label={m.share_role({ name: p.name || p.email })} bind:value={p.role}>
										<option value="view">{m.share_view()}</option>
										<option value="edit">{m.share_edit()}</option>
									</select>
									<button type="button" class="grid size-7 place-items-center rounded-md hover:bg-foreground/5" aria-label={m.share_remove({ name: p.name || p.email })} onclick={() => (people = people.filter((x) => x.user_id !== p.user_id))}><XIcon class="size-3.5" aria-hidden="true" /></button>
								</li>
							{:else}
								<li class="text-xs text-muted-foreground">{m.share_nobody()}</li>
							{/each}
						</ul>
						<div class="flex gap-2">
							<select class="h-8 min-w-0 flex-1 rounded-md border bg-background px-2 text-xs" aria-label={m.share_add()} bind:value={pick}>
								<option value="">{m.share_add()}</option>
								{#each candidates as c (c.user_id)}<option value={c.user_id}>{c.name || c.email}</option>{/each}
							</select>
							<Button type="button" size="sm" variant="outline" disabled={!pick} onclick={add}>{m.share_add_button()}</Button>
						</div>
					</div>
				{/if}
			</div>
			<Dialog.Footer>
				<Button variant="ghost" onclick={() => (open = false)}>{m.share_cancel()}</Button>
				<Button disabled={busy} onclick={save}>{m.share_save()}</Button>
			</Dialog.Footer>
		{/if}
	</Dialog.Content>
</Dialog.Root>
