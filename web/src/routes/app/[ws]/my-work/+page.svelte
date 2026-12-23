<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { errorText } from '#lib/errors';
	import { client, ok } from '#lib/api';
	import PriorityIcon from '#lib/priority-icon.svelte';
	import { formatDate, priorityClass, priorityLabel } from '#lib/priority';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import CalendarIcon from '@lucide/svelte/icons/calendar';
	import type { components } from '#lib/api/schema';

	type Item = components['schemas']['MyWorkItem'];
	const slug = $derived(page.params.ws ?? '');
	let items = $state<Item[]>([]);
	let loading = $state(true);
	const overdue = (d: string | null) => !!d && new Date(d + 'T23:59:59') < new Date();

	onMount(async () => {
		try {
			items = (await ok(client.GET('/api/v2/workspaces/{ws}/my-work', { params: { path: { ws: slug } } }))).items;
		} catch (e) {
			toast.error(errorText(e, m.mywork_error()));
		} finally {
			loading = false;
		}
	});
</script>

<div class="flex h-full flex-col">
	<header class="flex h-12 shrink-0 items-center gap-2 border-b px-4 text-sm">
		<span class="font-medium">{m.nav_your_work()}</span>
		{#if !loading}<span class="rounded bg-muted px-1.5 text-xs text-muted-foreground" data-testid="count">{items.length}</span>{/if}
		<span class="ml-2 hidden text-xs text-muted-foreground md:inline">{m.mywork_hint()}</span>
	</header>
	<div class="flex-1 overflow-y-auto">
		<ul data-testid="my-work">
			{#each items as item (item.project_id + '-' + item.sequence)}
				<li>
					<a href="/app/{slug}/projects/{item.project}/work-items?peek={item.sequence}" class="flex items-center gap-3 border-b px-4 py-3 text-sm hover:bg-accent/50">
						<span class="w-24 shrink-0 text-xs text-muted-foreground">{item.identifier}</span>
						<span class="min-w-0 flex-1">
							<span class="block truncate font-medium">{item.title}</span>
							<span class="block truncate text-xs text-muted-foreground">{item.project_name} · {item.state}</span>
						</span>
						<span class="hidden shrink-0 items-center gap-1 text-xs sm:inline-flex {priorityClass[item.priority]}"><PriorityIcon priority={item.priority} class="size-3.5" />{priorityLabel[item.priority]}</span>
						{#if item.due_date}
							<span class="flex shrink-0 items-center gap-1 text-xs {overdue(item.due_date) ? 'text-red-700 dark:text-red-400' : 'text-muted-foreground'}"><CalendarIcon class="size-3.5" aria-hidden="true" /> {formatDate(item.due_date)}</span>
						{/if}
					</a>
				</li>
			{:else}
				{#if !loading}<li class="px-4 py-20 text-center text-sm text-muted-foreground">{m.mywork_none()}</li>{/if}
			{/each}
		</ul>
	</div>
</div>

<svelte:head>
	<title>{m.nav_your_work()}</title>
</svelte:head>
