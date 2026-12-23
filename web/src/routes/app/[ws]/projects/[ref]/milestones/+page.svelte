<script lang="ts">
	import EmptyStep from '#lib/components/app/empty-step.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { errorText } from '#lib/errors';
	import { ApiError, client, ok } from '#lib/api';
	import { formatDate } from '#lib/priority';
	import { workspace } from '#lib/workspace.svelte';
	import { Button } from '#lib/components/ui/button';
	import { Input } from '#lib/components/ui/input';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import type { components } from '#lib/api/schema';

	type Group = components['schemas']['MilestoneGroup'];
	const slug = $derived(page.params.ws ?? '');
	const ref = $derived(page.params.ref ?? '');
	const project = $derived(workspace.projects.find((p) => p.identifier.toLowerCase() === ref.toLowerCase()));
	let groups = $state<Group[]>([]);
	let loading = $state(true);
	let off = $state(false);
	let name = $state('');
	let nameField = $state<HTMLInputElement | null>(null);
	let target = $state('');
	let itemsText = $state('');
	let nameError = $state('');
	let itemsError = $state('');
	let busy = $state(false);

	async function load() {
		try {
			groups = (await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/milestones', { params: { path: { ws: slug, ref } } }))).items;
		} catch (e) {
			if (e instanceof ApiError && e.status === 422) off = true;
			else toast.error(errorText(e, m.ms_error_load()));
		} finally {
			loading = false;
		}
	}
	onMount(load);

	async function add(e: Event) {
		e.preventDefault();
		nameError = itemsError = '';
		if (!name.trim()) return (nameError = m.ms_name_required());
		const keys = itemsText.split(/[,\s]+/).filter(Boolean).map((k) => k.toUpperCase());
		if (keys.some((k) => !/^[A-Z0-9]{1,10}-\d+$/.test(k))) return (itemsError = m.ms_bad_items());
		busy = true;
		try {
			await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/milestones', { params: { path: { ws: slug, ref } }, body: { name: name.trim(), ...(target ? { target_date: target } : {}), ...(keys.length ? { work_items: keys } : {}) } }));
			name = target = itemsText = '';
			await load();
		} catch (err) {
			toast.error(errorText(err, m.ms_error_create()));
		} finally {
			busy = false;
		}
	}
	const percent = (n: number) => Math.round(n * 100);
</script>

<div class="flex h-full flex-col">
	<div class="flex-1 overflow-y-auto">
		<div class="mx-auto max-w-3xl space-y-6 px-6 py-6">
			{#if off}
				<p class="text-sm text-muted-foreground" data-testid="off">{m.ms_off()}</p>
			{:else}
				<form class="flex flex-wrap items-start gap-2" onsubmit={add} novalidate>
					<div>
						<Input bind:ref={nameField} class="w-60" aria-label={m.ms_name()} placeholder={m.ms_placeholder()} aria-invalid={nameError ? 'true' : undefined} bind:value={name} />
						{#if nameError}<p class="mt-1 text-xs text-destructive" role="alert">{nameError}</p>{/if}
					</div>
					<input type="date" class="h-9 rounded-md border bg-background px-2 text-sm" aria-label={m.ms_target()} bind:value={target} />
					<div>
						<Input class="w-52" aria-label={m.ms_items_label()} placeholder={m.ms_items_placeholder()} aria-invalid={itemsError ? 'true' : undefined} bind:value={itemsText} />
						{#if itemsError}<p class="mt-1 text-xs text-destructive" role="alert">{itemsError}</p>{/if}
					</div>
					<Button type="submit" disabled={busy} aria-busy={busy}>{m.ms_add()}</Button>
				</form>

				{#each groups as g (g.module?.id ?? 'project')}
					<section aria-label={g.module?.name ?? m.ms_group_project()}>
						<h2 class="mb-2 text-sm font-medium">{g.module?.name ?? m.ms_group_project()}</h2>
						<ol class="divide-y rounded-lg border" data-testid="milestones">
							{#each g.milestones as ms (ms.id)}
								<li class="space-y-2 px-4 py-3 text-sm {ms.next ? 'bg-accent/40' : ''}">
									<div class="flex flex-wrap items-center gap-x-3 gap-y-1">
										<span class="font-medium">{ms.name}</span>
										{#if ms.next}<span class="rounded bg-primary px-1.5 py-0.5 text-[10px] font-medium text-primary-foreground">{m.ms_next()}</span>{/if}
										{#if ms.target_date}<span class="text-xs text-muted-foreground">{m.ms_target_on({ date: formatDate(ms.target_date) })}</span>{/if}
										<span class="ml-auto text-xs text-muted-foreground">{m.ms_items_count({ count: ms.progress.items })} · {m.ms_progress({ percent: percent(ms.progress.completed) })}</span>
									</div>
									<div class="h-1.5 overflow-hidden rounded bg-muted" role="img" aria-label={m.ms_progress({ percent: percent(ms.progress.completed) })}><div class="h-full bg-green-500" style="width:{percent(ms.progress.completed)}%"></div></div>
									{#if ms.work_items.length}
										<ul class="flex flex-wrap gap-1.5">
											{#each ms.work_items as key (key)}
												<li><a class="rounded border px-1.5 py-0.5 text-xs text-muted-foreground hover:bg-accent" href="/app/{slug}/projects/{ref}/work-items?peek={key.slice(key.lastIndexOf('-') + 1)}">{key}</a></li>
											{/each}
										</ul>
									{/if}
								</li>
							{:else}
								<li><EmptyStep text={m.ms_none()} label={m.ms_first()} onclick={() => nameField?.focus()} /></li>
							{/each}
						</ol>
					</section>
				{:else}
					{#if !loading}<EmptyStep text={m.ms_none()} label={m.ms_first()} onclick={() => nameField?.focus()} />{/if}
				{/each}
			{/if}
		</div>
	</div>
</div>

<svelte:head>
	<title>{m.nav_milestones()}</title>
</svelte:head>
