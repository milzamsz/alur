<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { reactionEmoji, reactionNames, toggled, type Reaction } from '#lib/reactions';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu';
	import { toast } from 'svelte-sonner';
	import SmilePlusIcon from '@lucide/svelte/icons/smile-plus';
	import { untrack } from 'svelte';

	// The reactions of a work item (no commentId) or of one of its comments (the list comes with the comment).
	let { slug, ref, seq, commentId, initial, canReact }: { slug: string; ref: string; seq: number; commentId?: string; initial?: Reaction[]; canReact: boolean } = $props();
	let list = $state<Reaction[]>(untrack(() => initial ?? []));

	$effect(() => {
		if (commentId) return;
		let gone = false;
		ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/reactions', { params: { path: { ws: slug, ref, seq } } }))
			.then((r) => !gone && (list = r.items))
			.catch(() => undefined);
		return () => (gone = true);
	});

	async function toggle(name: string) {
		const before = list;
		const had = before.find((r) => r.emoji === name)?.mine ?? false;
		list = toggled(before, name);
		try {
			const emoji = name as Reaction['emoji'] & ('thumbs_up' | 'thumbs_down' | 'smile' | 'tada' | 'confused' | 'heart' | 'rocket' | 'eyes');
			if (commentId) {
				const params = { params: { path: { ws: slug, ref, seq, id: commentId, emoji } } };
				await ok(had ? client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/comments/{id}/reactions/{emoji}', params) : client.PUT('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/comments/{id}/reactions/{emoji}', params));
			} else {
				const params = { params: { path: { ws: slug, ref, seq, emoji } } };
				await ok(had ? client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/reactions/{emoji}', params) : client.PUT('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/reactions/{emoji}', params));
			}
		} catch (e) {
			list = before;
			toast.error(errorText(e, m.react_error()));
		}
	}
</script>

<div class="flex flex-wrap items-center gap-1.5" data-testid="reactions">
	{#each list as r (r.emoji)}
		<button class="flex h-6 items-center gap-1 rounded-full border px-2 text-xs {r.mine ? 'border-primary/50 bg-accent' : ''}" aria-pressed={r.mine} aria-label={m.react_toggle({ emoji: r.emoji.replace('_', ' '), count: r.count })} disabled={!canReact} onclick={() => toggle(r.emoji)}>
			<span aria-hidden="true">{reactionEmoji[r.emoji]}</span><span class="tabular-nums">{r.count}</span>
		</button>
	{/each}
	{#if canReact}
		<DropdownMenu.Root>
			<DropdownMenu.Trigger class="grid size-6 place-items-center rounded-full border text-muted-foreground hover:bg-accent" aria-label={m.react_add()} data-testid="react-add"><SmilePlusIcon class="size-3.5" /></DropdownMenu.Trigger>
			<DropdownMenu.Content align="start" class="flex w-auto flex-wrap gap-1 p-1.5">
				{#each reactionNames as n (n)}
					<DropdownMenu.Item class="size-8 justify-center p-0 text-base" aria-label={n.replace('_', ' ')} onclick={() => toggle(n)}>{reactionEmoji[n]}</DropdownMenu.Item>
				{/each}
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	{/if}
</div>
