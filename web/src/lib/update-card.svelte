<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import type { components } from '#lib/api/schema';

	type Update = components['schemas']['ModuleUpdate'];
	let { update, author, where = '' }: { update: Update; author: string; where?: string } = $props();

	const health = $derived(
		{
			on_track: { label: m.upd_on_track(), cls: 'bg-green-100 text-green-900 dark:bg-green-950 dark:text-green-200' },
			at_risk: { label: m.upd_at_risk(), cls: 'bg-amber-100 text-amber-900 dark:bg-amber-950 dark:text-amber-200' },
			off_track: { label: m.upd_off_track(), cls: 'bg-red-100 text-red-900 dark:bg-red-950 dark:text-red-200' }
		}[update.health]
	);
	const when = (iso: string) => new Date(iso).toLocaleString(getLocale(), { dateStyle: 'medium', timeStyle: 'short' });
</script>

<article class="space-y-2 px-4 py-3 text-sm" data-testid="update" data-health={update.health}>
	<div class="flex flex-wrap items-center gap-x-3 gap-y-1">
		<span class="rounded px-1.5 py-0.5 text-xs font-medium {health.cls}">{health.label}</span>
		{#if where}<span class="text-xs text-muted-foreground">{where}</span>{/if}
		{#if update.progress !== null}<span class="text-xs text-muted-foreground">{m.upd_progress({ percent: update.progress })}</span>{/if}
		<span class="ml-auto text-xs text-muted-foreground">{author} · <time datetime={update.created_at}>{when(update.created_at)}</time></span>
	</div>
	{#if update.body}<p class="whitespace-pre-wrap break-words">{update.body}</p>{/if}
</article>
