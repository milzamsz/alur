<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { loadProjects, workspace } from '#lib/workspace.svelte';
	import { Button } from '#lib/components/ui/button';
	import { Input } from '#lib/components/ui/input';
	import * as Dialog from '#lib/components/ui/dialog';
	import { createForm } from '#lib/forms/form.svelte';
	import FieldError from '#lib/forms/field-error.svelte';
	import { newProject } from '#lib/forms/schemas';
	import { covers, coverOf, background, type Cover } from '#lib/projects/covers';
	import { emojis } from '#lib/projects/emojis';
	import { toast } from 'svelte-sonner';
	import ProjectMenu from '#lib/projects/project-menu.svelte';
	import { favorites, isFavorite, toggleFavorite, loadFavorites } from '#lib/favorites.svelte';
	import StarIcon from '@lucide/svelte/icons/star';
	import SearchIcon from '@lucide/svelte/icons/search';
	import ArrowDownUpIcon from '@lucide/svelte/icons/arrow-down-up';
	import FilterIcon from '@lucide/svelte/icons/list-filter';
	import UserIcon from '@lucide/svelte/icons/user-round';
	import GlobeIcon from '@lucide/svelte/icons/globe';
	import LockIcon from '@lucide/svelte/icons/lock';
	import type { components } from '#lib/api/schema';

	const slug = $derived(page.params.ws ?? '');
	let open = $state(false);
	let name = $state('');
	let identifier = $state('');
	let description = $state('');
	let touched = $state(false);
	let visibility = $state<'public' | 'private'>('public');
	let cover = $state<Cover | ''>('');
	let icon = $state('');
	let lead = $state('');
	let pickingCover = $state(false);
	let pickingIcon = $state(false);
	let members = $state<components['schemas']['Member'][]>([]);
	let templates = $state<components['schemas']['WorkspaceTemplate'][]>([]);
	let templateId = $state('');
	let templateData = $state<Record<string, unknown>>({});

	// the list: a search, a sort, and whether to show only the projects the person is in
	let query = $state('');
	let searching = $state(false);
	let sortDesc = $state(false);
	let joinedOnly = $state(false);
	const shown = $derived(
		workspace.projects
			.filter((p) => (!query.trim() || `${p.name} ${p.identifier}`.toLowerCase().includes(query.trim().toLowerCase())) && (!joinedOnly || p.role))
			.sort((a, b) => (sortDesc ? -1 : 1) * a.name.localeCompare(b.name))
	);

	$effect(() => {
		if (!touched) identifier = name.replace(/[^A-Za-z0-9]/g, '').toUpperCase().slice(0, 5);
	});
	const previewCover = $derived<Cover>(cover || coverOf({ identifier: identifier || 'X' }));

	const form = createForm({
		schema: newProject,
		values: () => ({ name, identifier, visibility }),
		submit: async (v) => {
			const body = { ...v, ...(description ? { description } : {}), ...(icon ? { icon } : {}), ...(cover ? { cover } : {}), ...(lead ? { lead_id: lead } : {}) };
			const p = await ok(client.POST('/api/v2/workspaces/{ws}/projects', { params: { path: { ws: slug } }, body }));
			await startFromTemplate(p.identifier);
			await loadProjects(slug);
			open = false;
			goto(`/app/${slug}/projects/${p.identifier}/work-items`);
		}
	});
	// A dialog opened again starts clean, and learns who can lead.
	$effect(() => {
		if (!open) return;
		form.clear();
		name = identifier = description = icon = lead = '';
		cover = '';
		touched = false;
		visibility = 'public';
		templateId = '';
		templateData = {};
		pickingCover = pickingIcon = false;
		ok(client.GET('/api/v2/workspaces/{ws}/templates', { params: { path: { ws: slug }, query: { kind: 'project' } } }))
			.then((r) => (templates = r.items))
			.catch(() => (templates = []));
		ok(client.GET('/api/v2/workspaces/{ws}/members', { params: { path: { ws: slug } } }))
			.then((r) => (members = r.items))
			.catch(() => (members = []));
	});

	// Choosing a template fills the form from it; what is typed afterwards still counts.
	function chooseTemplate(id: string) {
		templateId = id;
		const t = templates.find((x) => x.id === id);
		const d = (t?.data ?? {}) as Record<string, unknown>;
		templateData = d;
		const text = (k: string) => (typeof d[k] === 'string' ? (d[k] as string) : '');
		description = text('description');
		icon = text('icon');
		cover = (covers as readonly string[]).includes(text('cover')) ? (text('cover') as Cover) : '';
		visibility = text('visibility') === 'private' ? 'private' : 'public';
	}
	// What a template holds beyond the form — the features and the labels — is put on the project once it exists.
	async function startFromTemplate(ref: string) {
		const path = { ws: slug, ref };
		const features = templateData.features as Record<string, boolean> | undefined;
		try {
			if (features && Object.keys(features).length) await ok(client.PATCH('/api/v2/workspaces/{ws}/projects/{ref}', { params: { path }, body: { features } }));
			for (const name of (templateData.labels as string[] | undefined) ?? []) await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/labels', { params: { path }, body: { name } }));
		} catch (err) {
			toast.error(errorText(err, m.tp_error()));
		}
	}

	async function join(e: Event, ref: string) {
		e.preventDefault();
		e.stopPropagation();
		try {
			await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/join', { params: { path: { ws: slug, ref } } }));
			await loadProjects(slug);
		} catch (err) {
			toast.error(errorText(err, m.pj_join_error()));
		}
	}
	$effect(() => {
		loadFavorites(slug);
	});
	// The sidebar's plus sends people here with ?new=1 to start a project.
	$effect(() => {
		if (page.url.searchParams.get('new') !== '1') return;
		open = true;
		goto(page.url.pathname, { replaceState: true });
	});
	const label = (u: { name: string; email: string }) => u.name || u.email;
</script>

<div class="flex h-full flex-col">
	<header class="flex h-12 items-center gap-2 border-b px-4">
		<span class="text-sm font-medium">{m.nav_projects()}</span>
		<div class="ml-auto flex items-center gap-1.5">
			{#if searching}
				<input class="h-8 w-44 rounded-md border bg-background px-2 text-sm" aria-label={m.pj_search()} placeholder={m.pj_search()} bind:value={query} onblur={() => !query && (searching = false)} />
			{:else}
				<button class="grid size-8 place-items-center rounded-md hover:bg-foreground/5" aria-label={m.pj_search()} onclick={() => (searching = true)}><SearchIcon class="size-4" /></button>
			{/if}
			<button class="flex h-8 items-center gap-1.5 rounded-md border px-2.5 text-sm hover:bg-foreground/5" title={m.pj_sort()} aria-pressed={sortDesc} onclick={() => (sortDesc = !sortDesc)}><ArrowDownUpIcon class="size-3.5" />{sortDesc ? m.pj_sort_created() : m.pj_sort_name()}</button>
			<button class="grid size-8 place-items-center rounded-md border hover:bg-foreground/5 {joinedOnly ? 'bg-foreground/10' : ''}" aria-label={m.pj_filter()} aria-pressed={joinedOnly} title={joinedOnly ? m.pj_joined_only() : m.pj_all()} onclick={() => (joinedOnly = !joinedOnly)}><FilterIcon class="size-4" /></button>
			<Button size="sm" onclick={() => (open = true)}>{m.projects_add()}</Button>
		</div>
	</header>
	<div class="flex-1 overflow-y-auto p-5">
		{#if shown.length === 0}
			<div class="py-10 text-center text-sm text-muted-foreground">
				<p>{workspace.projects.length === 0 ? m.projects_none() : m.pj_none_match()}</p>
				{#if workspace.projects.length === 0 && !workspace.loading}<Button class="mt-3" size="sm" variant="outline" onclick={() => (open = true)}>{m.projects_first()}</Button>{/if}
			</div>
		{:else}
			<ul class="grid gap-4 sm:grid-cols-2 xl:grid-cols-3" data-testid="project-cards">
				{#each shown as p (p.id)}
					<li class="group relative overflow-hidden rounded-xl border bg-card transition-shadow focus-within:shadow-md hover:shadow-md" data-testid="project-card">
						<a class="absolute inset-0 z-0" href="/app/{slug}/projects/{p.identifier}/work-items" aria-label={p.name}></a>
						<div class="relative h-24" style="background: {background(coverOf(p))}">
							<span class="absolute left-3 top-3 grid size-9 place-items-center rounded-lg bg-white/90 text-lg shadow-sm">{p.icon || p.identifier.slice(0, 1)}</span>
							<div class="absolute right-2 top-2 z-10 flex gap-1">
								<ProjectMenu {slug} project={p} class="grid size-7 place-items-center rounded-md bg-white/90 text-neutral-800 shadow-sm hover:bg-white" />
								<button type="button" class="grid size-7 place-items-center rounded-md bg-white/90 text-neutral-800 shadow-sm hover:bg-white" aria-label={isFavorite('project', p.id) ? m.pm2_unstar() : m.pm2_star()} aria-pressed={isFavorite('project', p.id)} data-testid="project-star" onclick={() => toggleFavorite(slug, 'project', p.id)}><StarIcon class="size-4 {isFavorite('project', p.id) ? 'fill-amber-400 text-amber-500' : ''}" /></button>
							</div>
							<div class="pointer-events-none absolute inset-x-0 bottom-0 h-8 bg-gradient-to-b from-transparent to-card"></div>
						</div>
						<div class="pointer-events-none relative space-y-1 px-4 pb-3 pt-1">
							<div class="flex items-center gap-1.5"><span class="truncate text-sm font-semibold">{p.name}</span>{#if p.visibility === 'private'}<LockIcon class="size-3 shrink-0 text-muted-foreground" aria-label={m.common_private()} />{/if}</div>
							<div class="text-xs text-muted-foreground">{p.identifier}</div>
							<div class="flex items-center gap-1.5 text-xs text-muted-foreground"><UserIcon class="size-3.5" /> {p.lead_name || m.pj_no_lead()}</div>
						</div>
						<div class="relative flex items-center border-t px-4 py-2.5">
							{#if p.role}<span class="rounded bg-emerald-50 px-2 py-0.5 text-xs font-medium text-emerald-800">{m.pj_joined()}</span>
							{:else}<button class="relative z-10 rounded border px-2 py-0.5 text-xs font-medium hover:bg-foreground/5" onclick={(e) => join(e, p.identifier)}>{m.pj_join()}</button>{/if}
						</div>
					</li>
				{/each}
			</ul>
		{/if}
	</div>
</div>

<Dialog.Root bind:open>
	<Dialog.Content class="w-[min(94vw,56rem)] gap-0 overflow-hidden p-0 sm:max-w-none">
		<Dialog.Title class="sr-only">{m.projects_add()}</Dialog.Title>
		<Dialog.Description class="sr-only">{m.projects_create_description()}</Dialog.Description>
		<div class="relative h-56" style="background: {background(previewCover)}" data-testid="project-cover">
			<button type="button" class="absolute bottom-2 right-3 rounded-md bg-white/90 px-2 py-1 text-xs font-medium text-neutral-900 shadow-sm" onclick={() => (pickingCover = !pickingCover)}>{m.pj_change_cover()}</button>
		</div>
		{#if pickingCover}
			<div class="flex flex-wrap gap-2 border-b px-8 py-3" role="group" aria-label={m.pj_change_cover()}>
				{#each covers as c (c)}
					<button type="button" class="size-10 rounded-md border-2 {previewCover === c ? 'border-foreground' : 'border-transparent'}" style="background: {background(c)}" aria-label={m.pj_cover({ name: c })} aria-pressed={previewCover === c} onclick={() => ((cover = c), (pickingCover = false))}></button>
				{/each}
			</div>
		{/if}
		<form class="space-y-4 px-8 pb-6 pt-0" onsubmit={form.submit} novalidate>
			<div class="-mt-4 relative">
				<button type="button" class="grid size-11 place-items-center rounded-lg border bg-background text-2xl shadow-sm" aria-label={m.pj_emoji()} aria-expanded={pickingIcon} onclick={() => (pickingIcon = !pickingIcon)}>{icon || '🙂'}</button>
				{#if pickingIcon}
					<div class="absolute left-0 top-12 z-20 grid w-72 grid-cols-8 gap-1 rounded-lg border bg-popover p-2 shadow-lg" role="listbox" aria-label={m.pj_emoji()}>
						{#each emojis as e (e)}<button type="button" class="grid size-8 place-items-center rounded hover:bg-foreground/10" onclick={() => ((icon = e), (pickingIcon = false))}>{e}</button>{/each}
					</div>
				{/if}
			</div>
			{#if templates.length}
				<select class="h-9 w-full rounded-md border bg-background px-3 text-sm" aria-label={m.tp_use()} value={templateId} onchange={(e) => chooseTemplate(e.currentTarget.value)}>
					<option value="">{m.tp_use_none()}</option>
					{#each templates as t (t.id)}<option value={t.id}>{t.name}</option>{/each}
				</select>
			{/if}
			<div class="grid grid-cols-[1fr_12rem] gap-3">
				<div>
					<Input {...form.field('name')} placeholder={m.projects_name()} aria-label={m.projects_name()} bind:value={name} />
					<FieldError name="name" error={form.errors.name} />
				</div>
				<div>
					<Input {...form.field('identifier')} placeholder="CODE" aria-label={m.projects_code()} maxlength={10} bind:value={identifier} oninput={() => (touched = true)} />
					<FieldError name="identifier" error={form.errors.identifier} />
				</div>
			</div>
			<textarea class="min-h-36 w-full rounded-md border bg-background p-3 text-sm" aria-label={m.pj_description()} placeholder={m.pj_description()} bind:value={description}></textarea>
			<div class="flex flex-wrap gap-2">
				<label class="flex h-8 items-center gap-1.5 rounded-md border px-2 text-xs">{#if visibility === 'public'}<GlobeIcon class="size-3.5" />{:else}<LockIcon class="size-3.5" />{/if}
					<select class="bg-transparent outline-none" name="visibility" aria-label={m.projects_visibility()} bind:value={visibility}><option value="public">{m.pj_public()}</option><option value="private">{m.pj_private()}</option></select></label>
				<label class="flex h-8 items-center gap-1.5 rounded-md border px-2 text-xs"><UserIcon class="size-3.5" />
					<select class="max-w-40 bg-transparent outline-none" aria-label={m.pj_lead()} bind:value={lead}><option value="">{m.pj_no_lead_option()}</option>{#each members as u (u.user_id)}<option value={u.user_id}>{label(u)}</option>{/each}</select></label>
			</div>
			{#if form.formError && Object.keys(form.errors).length === 0}<p class="text-sm text-destructive" role="alert">{form.formError}</p>{/if}
			<div class="flex justify-end gap-2 border-t pt-3">
				<Button type="button" variant="outline" onclick={() => (open = false)}>{m.members_cancel()}</Button>
				<Button type="submit" aria-busy={form.busy} disabled={form.busy}>{m.projects_create()}</Button>
			</div>
		</form>
	</Dialog.Content>
</Dialog.Root>

<svelte:head>
	<title>{m.title_projects()}</title>
</svelte:head>
