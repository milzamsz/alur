<script lang="ts">
	import { confirmDialog } from '#lib/confirm.svelte';
	import EmptyStep from '#lib/components/app/empty-step.svelte';
	import ListSkeleton from '#lib/components/list-skeleton.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { formatDate } from '#lib/priority';
	import { onLive, debounced } from '#lib/live.svelte';
	import { toast } from 'svelte-sonner';
	import type { components } from '#lib/api/schema';
	import ChevronDownIcon from '@lucide/svelte/icons/chevron-down';
	import XIcon from '@lucide/svelte/icons/x';

	type Initiative = components['schemas']['Initiative'];
	type Update = components['schemas']['InitiativeUpdate'];
	type Project = components['schemas']['Project'];

	const slug = $derived(page.params.ws ?? '');
	const statuses = ['draft', 'active', 'completed', 'cancelled'] as const;
	const healths = ['on_track', 'at_risk', 'off_track'] as const;
	const statusLabel = (s: string) => ({ draft: m.ini_status_draft(), active: m.ini_status_active(), completed: m.ini_status_completed(), cancelled: m.ini_status_cancelled() })[s] ?? s;
	const healthLabel = (h: string) => ({ on_track: m.ini_health_on_track(), at_risk: m.ini_health_at_risk(), off_track: m.ini_health_off_track() })[h] ?? h;

	let items = $state<Initiative[]>([]);
	let projects = $state<Project[]>([]);
	let loading = $state(true);
	let failed = $state('');
	let open = $state('');
	let updates = $state<Update[]>([]);
	let name = $state('');
	let nameField = $state<HTMLInputElement>();
	let status = $state<(typeof statuses)[number]>('active');
	let target = $state('');
	let creating = $state(false);
	let nameError = $state('');
	let news = $state('');
	let health = $state<(typeof healths)[number]>('on_track');

	async function load() {
		try {
			const [i, p] = await Promise.all([ok(client.GET('/api/v2/workspaces/{ws}/initiatives', { params: { path: { ws: slug } } })), ok(client.GET('/api/v2/workspaces/{ws}/projects', { params: { path: { ws: slug } } }))]);
			items = i.items;
			projects = p.items;
			failed = '';
		} catch (e) {
			failed = errorText(e, m.ini_error());
		} finally {
			loading = false;
		}
	}
	$effect(() => {
		void slug;
		load();
	});
	const soon = debounced(load);
	$effect(() => onLive((e) => (/^(work_item|project)\./.test(e.type) || e.type === 'resync') && soon()));

	async function loadUpdates(id: string) {
		try {
			updates = (await ok(client.GET('/api/v2/workspaces/{ws}/initiatives/{id}/updates', { params: { path: { ws: slug, id } } }))).items;
		} catch {
			updates = [];
		}
	}
	function toggle(id: string) {
		open = open === id ? '' : id;
		updates = [];
		if (open) loadUpdates(open);
	}

	async function create(e: Event) {
		e.preventDefault();
		if (creating) return;
		nameError = '';
		if (!name.trim()) {
			nameError = m.ini_name();
			return;
		}
		creating = true;
		try {
			const made = await ok(client.POST('/api/v2/workspaces/{ws}/initiatives', { params: { path: { ws: slug } }, body: { name, status, target_date: target } }));
			name = '';
			target = '';
			await load();
			toast.success(m.ini_saved());
			open = made.id;
			loadUpdates(made.id);
		} catch (err) {
			nameError = errorText(err, m.ini_error_save());
		} finally {
			creating = false;
		}
	}
	async function change(i: Initiative, body: components['schemas']['InitiativeInput']) {
		try {
			await ok(client.PATCH('/api/v2/workspaces/{ws}/initiatives/{id}', { params: { path: { ws: slug, id: i.id } }, body }));
			await load();
			toast.success(m.ini_saved());
		} catch (err) {
			toast.error(errorText(err, m.ini_error_save()));
		}
	}
	async function link(i: Initiative, project: string, on: boolean) {
		try {
			const params = { params: { path: { ws: slug, id: i.id, project } } };
			await ok(on ? client.PUT('/api/v2/workspaces/{ws}/initiatives/{id}/projects/{project}', params) : client.DELETE('/api/v2/workspaces/{ws}/initiatives/{id}/projects/{project}', params));
			await load();
		} catch (err) {
			toast.error(errorText(err, m.ini_error_save()));
		}
	}
	async function post(i: Initiative, e: Event) {
		e.preventDefault();
		if (!news.trim()) return;
		try {
			await ok(client.POST('/api/v2/workspaces/{ws}/initiatives/{id}/updates', { params: { path: { ws: slug, id: i.id } }, body: { health, body: news } }));
			news = '';
			await loadUpdates(i.id);
		} catch (err) {
			toast.error(errorText(err, m.ini_error_save()));
		}
	}
	async function remove(i: Initiative) {
		if (!(await confirmDialog({ title: m.ini_confirm_delete({ name: i.name }), action: m.confirm_delete() }))) return;
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/initiatives/{id}', { params: { path: { ws: slug, id: i.id } } }));
			open = '';
			await load();
			toast.success(m.ini_deleted());
		} catch (err) {
			toast.error(errorText(err, m.ini_error_save()));
		}
	}
	const pct = (i: Initiative) => (i.progress.items ? Math.round((i.progress.completed / i.progress.items) * 100) : 0);
	const free = (i: Initiative) => projects.filter((p) => !i.projects.some((x) => x.id === p.id));
</script>

<svelte:head><title>{m.ini_title()}</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-4xl space-y-6 p-6">
		<h1 class="text-lg font-semibold">{m.ini_title()}</h1>

		<form class="flex flex-wrap items-end gap-3 rounded-lg border p-3" onsubmit={create} aria-label={m.ini_new()}>
			<label class="flex min-w-48 flex-1 flex-col gap-1 text-sm">
				<span class="text-muted-foreground">{m.ini_name()}</span>
				<input bind:this={nameField} class="h-9 rounded-md border bg-background px-3" bind:value={name} maxlength="120" aria-invalid={nameError ? 'true' : undefined} />
			</label>
			<label class="flex flex-col gap-1 text-sm">
				<span class="text-muted-foreground">{m.ini_status()}</span>
				<select class="h-9 rounded-md border bg-background px-2" bind:value={status}>
					{#each statuses as s}<option value={s}>{statusLabel(s)}</option>{/each}
				</select>
			</label>
			<label class="flex flex-col gap-1 text-sm">
				<span class="text-muted-foreground">{m.ini_target()}</span>
				<input type="date" class="h-9 rounded-md border bg-background px-2" bind:value={target} />
			</label>
			<button class="h-9 rounded-md bg-primary px-3 text-sm font-medium text-primary-foreground disabled:opacity-60" disabled={creating}>{m.ini_create()}</button>
			{#if nameError}<p role="alert" class="w-full text-sm text-destructive">{nameError}</p>{/if}
		</form>

		{#if loading}
			<ListSkeleton />
		{:else if failed}
			<p role="alert" class="text-sm">{failed}</p>
		{:else if items.length === 0}
			<EmptyStep text={m.ini_none()} hint={m.ini_none_hint()} label={m.ini_first()} onclick={() => nameField?.focus()} />
		{:else}
			<ul class="space-y-3" data-testid="initiatives">
				{#each items as i (i.id)}
					<li class="rounded-lg border bg-card" aria-label={i.name}>
						<button class="flex w-full items-center gap-3 p-3 text-left" aria-expanded={open === i.id} onclick={() => toggle(i.id)}>
							<ChevronDownIcon class="size-4 shrink-0 text-muted-foreground transition-transform {open === i.id ? '' : '-rotate-90'}" />
							<span class="min-w-0 flex-1">
								<span class="block truncate font-medium">{i.name}</span>
								<span class="block text-xs text-muted-foreground">{statusLabel(i.status)}{#if i.target_date} · {formatDate(i.target_date)}{/if}</span>
							</span>
							<span class="w-40 shrink-0">
								<span class="block h-1.5 overflow-hidden rounded-full bg-foreground/10"><span class="block h-full bg-primary" style="width:{pct(i)}%"></span></span>
								<span class="mt-1 block text-xs text-muted-foreground" data-testid="ini-progress">{i.progress.items ? m.ini_progress({ done: i.progress.completed, total: i.progress.items }) : m.ini_no_items()}</span>
							</span>
						</button>
						{#if open === i.id}
							<div class="space-y-5 border-t p-3">
								<div class="flex flex-wrap gap-3">
									<label class="flex flex-col gap-1 text-sm">
										<span class="text-muted-foreground">{m.ini_status()}</span>
										<select class="h-9 rounded-md border bg-background px-2" value={i.status} onchange={(e) => change(i, { status: e.currentTarget.value as (typeof statuses)[number] })}>
											{#each statuses as s}<option value={s}>{statusLabel(s)}</option>{/each}
										</select>
									</label>
									<label class="flex flex-col gap-1 text-sm">
										<span class="text-muted-foreground">{m.ini_target()}</span>
										<input type="date" class="h-9 rounded-md border bg-background px-2" value={i.target_date ?? ''} onchange={(e) => change(i, { target_date: e.currentTarget.value })} />
									</label>
								</div>

								<section data-testid="ini-projects" class="space-y-2">
									<h2 class="text-sm font-medium">{m.ini_projects()}</h2>
									{#if i.projects.length === 0}
										<p class="text-sm text-muted-foreground">{m.ini_no_projects()}</p>
									{:else}
										<ul class="flex flex-wrap gap-2">
											{#each i.projects as p (p.id)}
												<li class="flex items-center gap-1 rounded-md border bg-background py-1 pl-2 pr-1 text-sm">
													{p.name}
													<button class="grid size-5 place-items-center rounded text-muted-foreground hover:bg-foreground/[.06]" aria-label={m.ini_remove_project({ name: p.name })} onclick={() => link(i, p.id, false)}><XIcon class="size-3.5" /></button>
												</li>
											{/each}
										</ul>
									{/if}
									{#if free(i).length > 0}
										<select class="h-9 rounded-md border bg-background px-2 text-sm" aria-label={m.ini_add_project()} onchange={(e) => { const v = e.currentTarget.value; e.currentTarget.value = ''; if (v) link(i, v, true); }}>
											<option value="">{m.ini_add_project()}</option>
											{#each free(i) as p (p.id)}<option value={p.id}>{p.name}</option>{/each}
										</select>
									{/if}
								</section>

								<section data-testid="ini-updates" class="space-y-2">
									<h2 class="text-sm font-medium">{m.ini_updates()}</h2>
									<form class="flex flex-wrap items-start gap-2" onsubmit={(e) => post(i, e)}>
										<textarea class="min-h-16 min-w-56 flex-1 rounded-md border bg-background p-2 text-sm" bind:value={news} aria-label={m.ini_update_body()} placeholder={m.ini_update_body()} maxlength="5000"></textarea>
										<select class="h-9 rounded-md border bg-background px-2 text-sm" bind:value={health} aria-label={m.ini_health()}>
											{#each healths as h}<option value={h}>{healthLabel(h)}</option>{/each}
										</select>
										<button class="h-9 rounded-md border px-3 text-sm font-medium hover:bg-foreground/[.04]">{m.ini_post_update()}</button>
									</form>
									{#if updates.length === 0}
										<p class="text-sm text-muted-foreground">{m.ini_no_updates()}</p>
									{:else}
										<ul class="space-y-2">
											{#each updates as u (u.id)}
												<li class="rounded-md border p-2 text-sm"><span class="text-xs font-medium text-muted-foreground">{healthLabel(u.health)}</span><p class="whitespace-pre-wrap">{u.body}</p></li>
											{/each}
										</ul>
									{/if}
								</section>

								<button class="text-sm text-destructive hover:underline" onclick={() => remove(i)}>{m.ini_delete()}</button>
							</div>
						{/if}
					</li>
				{/each}
			</ul>
		{/if}
	</div>
</div>
