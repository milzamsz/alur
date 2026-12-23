<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { toast } from 'svelte-sonner';
	import BellIcon from '@lucide/svelte/icons/bell';
	import BellRingIcon from '@lucide/svelte/icons/bell-ring';

	let { slug, ref, seq }: { slug: string; ref: string; seq: number } = $props();
	const path = $derived({ ws: slug, ref, seq });
	let on = $state(false);
	let followers = $state(0);
	let busy = $state(false);

	$effect(() => {
		let gone = false;
		ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/subscription', { params: { path } }))
			.then((r) => !gone && ((on = r.subscribed), (followers = r.followers)))
			.catch(() => undefined);
		return () => (gone = true);
	});

	async function toggle() {
		if (busy) return;
		busy = true;
		try {
			const r = await ok(
				on
					? client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/subscription', { params: { path } })
					: client.PUT('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/subscription', { params: { path } })
			);
			on = r.subscribed;
			followers = r.followers;
		} catch (e) {
			toast.error(errorText(e));
		} finally {
			busy = false;
		}
	}
</script>

<button
	class="flex h-7 items-center gap-1.5 rounded-md border px-2 text-xs hover:bg-accent {on ? 'bg-accent' : ''}"
	aria-pressed={on}
	title={m.peek_followers({ count: followers })}
	onclick={toggle}
	data-testid="follow"
>
	{#if on}<BellRingIcon class="size-3.5" /> {m.peek_following()}{:else}<BellIcon class="size-3.5" /> {m.peek_follow()}{/if}
	<span class="text-muted-foreground" data-testid="followers">{followers}</span>
</button>
