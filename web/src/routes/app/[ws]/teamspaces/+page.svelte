<script lang="ts">
	import { confirmDialog } from '#lib/confirm.svelte';
	import ListSkeleton from '#lib/components/list-skeleton.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { members, loadMembers } from '#lib/members.svelte';
	import { toast } from 'svelte-sonner';
	import type { components } from '#lib/api/schema';
	import ChevronDownIcon from '@lucide/svelte/icons/chevron-down';
	import XIcon from '@lucide/svelte/icons/x';

	type Teamspace = components['schemas']['Teamspace'];
	type Project = components['schemas']['Project'];

	const slug = $derived(page.params.ws ?? '');
	let items = $state<Teamspace[]>([]);
	let projects = $state<Project[]>([]);
	let loading = $state(true);
	let failed = $state('');
	let open = $state('');
	let name = $state('');
	let nameError = $state('');
	let description = $state('');

	async function load() {
		try {
			const [t, p] = await Promise.all([ok(client.GET('/api/v2/workspaces/{ws}/teamspaces', { params: { path: { ws: slug } } })), ok(client.GET('/api/v2/workspaces/{ws}/projects', { params: { path: { ws: slug } } }))]);
			items = t.items;
			projects = p.items;
			failed = '';
		} catch (e) {
			failed = errorText(e, m.team_error());
		} finally {
			loading = false;
		}
	}
	$effect(() => {
		void slug;
		void loadMembers(slug);
		load();
	});
	function toggle(t: Teamspace) {
		open = open === t.id ? '' : t.id;
		description = t.description;
	}
	async function create(e: Event) {
		e.preventDefault();
		nameError = '';
		if (!name.trim()) {
			nameError = m.team_name();
			return;
		}
		try {
			const made = await ok(client.POST('/api/v2/workspaces/{ws}/teamspaces', { params: { path: { ws: slug } }, body: { name } }));
			name = '';
			await load();
			open = made.id;
			description = made.description;
		} catch (err) {
			nameError = errorText(err, m.team_error_save());
		}
	}
	async function save(t: Teamspace) {
		try {
			await ok(client.PATCH('/api/v2/workspaces/{ws}/teamspaces/{id}', { params: { path: { ws: slug, id: t.id } }, body: { description } }));
			await load();
			toast.success(m.team_saved());
		} catch (err) {
			toast.error(errorText(err, m.team_error_save()));
		}
	}
	async function person(t: Teamspace, user: string, on: boolean) {
		try {
			const params = { params: { path: { ws: slug, id: t.id, user } } };
			await ok(on ? client.PUT('/api/v2/workspaces/{ws}/teamspaces/{id}/members/{user}', params) : client.DELETE('/api/v2/workspaces/{ws}/teamspaces/{id}/members/{user}', params));
			await load();
		} catch (err) {
			toast.error(errorText(err, m.team_error_save()));
		}
	}
	async function project(t: Teamspace, id: string, on: boolean) {
		try {
			const params = { params: { path: { ws: slug, id: t.id, project: id } } };
			await ok(on ? client.PUT('/api/v2/workspaces/{ws}/teamspaces/{id}/projects/{project}', params) : client.DELETE('/api/v2/workspaces/{ws}/teamspaces/{id}/projects/{project}', params));
			await load();
		} catch (err) {
			toast.error(errorText(err, m.team_error_save()));
		}
	}
	async function remove(t: Teamspace) {
		if (!(await confirmDialog({ title: m.team_confirm_delete({ name: t.name }), action: m.confirm_delete() }))) return;
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/teamspaces/{id}', { params: { path: { ws: slug, id: t.id } } }));
			open = '';
			await load();
			toast.success(m.team_deleted());
		} catch (err) {
			toast.error(errorText(err, m.team_error_save()));
		}
	}
	const freePeople = (t: Teamspace) => Object.entries(members.byId).filter(([id]) => !t.members.some((x) => x.user_id === id));
	const freeProjects = (t: Teamspace) => projects.filter((p) => !t.projects.some((x) => x.id === p.id));
</script>

<svelte:head><title>{m.nav_teamspaces()}</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-4xl space-y-6 p-6">
		<h1 class="text-lg font-semibold">{m.nav_teamspaces()}</h1>

		<form class="flex flex-wrap items-end gap-3 rounded-lg border p-3" onsubmit={create} aria-label={m.team_new()}>
			<label class="flex min-w-48 flex-1 flex-col gap-1 text-sm">
				<span class="text-muted-foreground">{m.team_name()}</span>
				<input class="h-9 rounded-md border bg-background px-3" bind:value={name} maxlength="80" aria-invalid={nameError ? 'true' : undefined} />
			</label>
			<button class="h-9 rounded-md bg-primary px-3 text-sm font-medium text-primary-foreground">{m.team_create()}</button>
			{#if nameError}<p role="alert" class="w-full text-sm text-destructive">{nameError}</p>{/if}
		</form>

		{#if loading}
			<ListSkeleton />
		{:else if failed}
			<p role="alert" class="text-sm">{failed}</p>
		{:else if items.length === 0}
			<div class="rounded-lg border border-dashed p-8 text-center">
				<p class="font-medium">{m.team_none()}</p>
				<p class="mt-1 text-sm text-muted-foreground">{m.team_none_hint()}</p>
			</div>
		{:else}
			<ul class="space-y-3" data-testid="teamspaces">
				{#each items as t (t.id)}
					<li class="rounded-lg border bg-card" aria-label={t.name}>
						<button class="flex w-full items-center gap-3 p-3 text-left" aria-expanded={open === t.id} onclick={() => toggle(t)}>
							<ChevronDownIcon class="size-4 shrink-0 text-muted-foreground transition-transform {open === t.id ? '' : '-rotate-90'}" />
							<span class="min-w-0 flex-1">
								<span class="block truncate font-medium">{t.name}</span>
								{#if t.description}<span class="block truncate text-xs text-muted-foreground">{t.description}</span>{/if}
							</span>
							<span class="shrink-0 text-xs text-muted-foreground">{m.team_summary({ people: t.members.length, projects: t.projects.length })}</span>
						</button>
						{#if open === t.id}
							<div class="space-y-5 border-t p-3">
								<div class="flex flex-wrap items-end gap-2">
									<label class="flex min-w-56 flex-1 flex-col gap-1 text-sm">
										<span class="text-muted-foreground">{m.team_description()}</span>
										<input class="h-9 rounded-md border bg-background px-3" bind:value={description} maxlength="2000" />
									</label>
									<button class="h-9 rounded-md border px-3 text-sm hover:bg-foreground/[.04]" onclick={() => save(t)}>{m.team_save()}</button>
								</div>

								<section data-testid="team-people" class="space-y-2">
									<h2 class="text-sm font-medium">{m.team_people()}</h2>
									{#if t.members.length === 0}
										<p class="text-sm text-muted-foreground">{m.team_no_people()}</p>
									{:else}
										<ul class="flex flex-wrap gap-2">
											{#each t.members as p (p.user_id)}
												<li class="flex items-center gap-1 rounded-md border bg-background py-1 pl-2 pr-1 text-sm">
													{p.name}
													<button class="grid size-5 place-items-center rounded text-muted-foreground hover:bg-foreground/[.06]" aria-label={m.team_remove_person({ name: p.name })} onclick={() => person(t, p.user_id, false)}><XIcon class="size-3.5" /></button>
												</li>
											{/each}
										</ul>
									{/if}
									{#if freePeople(t).length > 0}
										<select class="h-9 rounded-md border bg-background px-2 text-sm" aria-label={m.team_add_person()} onchange={(e) => { const v = e.currentTarget.value; e.currentTarget.value = ''; if (v) person(t, v, true); }}>
											<option value="">{m.team_add_person()}</option>
											{#each freePeople(t) as [id, p] (id)}<option value={id}>{p.name || p.email}</option>{/each}
										</select>
									{/if}
								</section>

								<section data-testid="team-projects" class="space-y-2">
									<h2 class="text-sm font-medium">{m.team_projects()}</h2>
									{#if t.projects.length === 0}
										<p class="text-sm text-muted-foreground">{m.team_no_projects()}</p>
									{:else}
										<ul class="flex flex-wrap gap-2">
											{#each t.projects as p (p.id)}
												<li class="flex items-center gap-1 rounded-md border bg-background py-1 pl-2 pr-1 text-sm">
													{p.name}
													<button class="grid size-5 place-items-center rounded text-muted-foreground hover:bg-foreground/[.06]" aria-label={m.team_remove_project({ name: p.name })} onclick={() => project(t, p.id, false)}><XIcon class="size-3.5" /></button>
												</li>
											{/each}
										</ul>
									{/if}
									{#if freeProjects(t).length > 0}
										<select class="h-9 rounded-md border bg-background px-2 text-sm" aria-label={m.team_add_project()} onchange={(e) => { const v = e.currentTarget.value; e.currentTarget.value = ''; if (v) project(t, v, true); }}>
											<option value="">{m.team_add_project()}</option>
											{#each freeProjects(t) as p (p.id)}<option value={p.id}>{p.name}</option>{/each}
										</select>
									{/if}
								</section>

								<button class="text-sm text-destructive hover:underline" onclick={() => remove(t)}>{m.team_delete()}</button>
							</div>
						{/if}
					</li>
				{/each}
			</ul>
		{/if}
	</div>
</div>
