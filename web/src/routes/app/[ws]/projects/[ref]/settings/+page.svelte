<script lang="ts">
	import { confirmDialog } from '#lib/confirm.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { errorText } from '#lib/errors';
	import { ApiError, client, ok } from '#lib/api';
	import { featureNames, stateGroups, type Project, type ProjectChanges, type StateInput, type StateRow } from '#lib/types';
	import { loadProjects } from '#lib/workspace.svelte';
	import { Button } from '#lib/components/ui/button';
	import { Input } from '#lib/components/ui/input';
	import StateColorPicker from '#lib/work-items/state-color-picker.svelte';
	import { defaultStateColor } from '#lib/work-items/state-colors';
	import * as Popover from '#lib/components/ui/popover';
	import LabelsManager from '#lib/projects/labels-manager.svelte';
	import PublishSection from '#lib/projects/publish-section.svelte';
	import TemplatesManager from '#lib/work-items/templates-manager.svelte';
	import EstimateManager from '#lib/work-items/estimate-manager.svelte';
	import TypesManager from '#lib/work-items/types-manager.svelte';
	import WorkflowManager from '#lib/work-items/workflow-manager.svelte';
	import { onMount } from 'svelte';
	import { covers, coverOf, background, type Cover } from '#lib/projects/covers';
	import { emojis } from '#lib/projects/emojis';
	import { toast } from 'svelte-sonner';
	import { createForm } from '#lib/forms/form.svelte';
	import FieldError from '#lib/forms/field-error.svelte';
	import { newState as newStateSchema, projectCode, projectGeneral } from '#lib/forms/schemas';

	const slug = $derived(page.params.ws ?? '');
	const ref = $derived(page.params.ref ?? '');
	const base = $derived(`/workspaces/${slug}/projects/${ref}`);

	let project = $state<Project | null>(null);
	let states = $state<StateRow[]>([]);
	let name = $state('');
	let description = $state('');
	let code = $state('');
	let labels = $state<Record<string, string>>({});
	let newState = $state<{ name: string; group: StateRow['state_group']; color: string }>({ name: '', group: 'unstarted', color: defaultStateColor });
	let error = $state('');
	// the banner and the details beside the name: cover, icon, lead, network and time zone, saved together
	let cover = $state<Cover | ''>('');
	let icon = $state('');
	let lead = $state('');
	let network = $state<'public' | 'private'>('public');
	let timezone = $state('UTC');
	let defaultLayout = $state('list');
	let pickingCover = $state(false);
	let pickingIcon = $state(false);
	let members = $state<{ user_id: string; name: string; email: string }[]>([]);
	const zones = (() => {
		try {
			return (Intl as unknown as { supportedValuesOf: (k: string) => string[] }).supportedValuesOf('timeZone');
		} catch {
			return ['UTC'];
		}
	})();
	const dirty = $derived(!!project && (cover !== (project.cover ?? '') || icon !== (project.icon ?? '') || lead !== (project.lead_id ?? '') || network !== project.visibility || timezone !== (project.timezone ?? 'UTC') || defaultLayout !== (project.default_layout ?? 'list')));
	const created = $derived(project?.created_at ? new Intl.DateTimeFormat(undefined, { year: 'numeric', month: 'short', day: 'numeric' }).format(new Date(project.created_at)) : '');
	async function saveDetails(e: Event) {
		e.preventDefault();
		await save({ cover, icon, visibility: network, timezone, default_layout: defaultLayout, lead_id: lead } as ProjectChanges, m.ps_updated());
		if (project) syncDetails(project);
	}
	function syncDetails(p: Project) {
		cover = (p.cover as Cover | '') ?? '';
		icon = p.icon ?? '';
		lead = p.lead_id ?? '';
		network = p.visibility;
		timezone = p.timezone ?? 'UTC';
		defaultLayout = p.default_layout ?? 'list';
	}

	const featureNames_: Record<string, () => string> = { views: m.feature_views, pages: m.feature_pages, cycles: m.feature_cycles, modules: m.feature_modules, milestones: m.feature_milestones, intake: m.feature_intake, time: m.feature_time };
	const featureName = (f: string) => featureNames_[f]?.() ?? f;
	const groupNames: Record<string, () => string> = { backlog: m.state_group_backlog, unstarted: m.state_group_unstarted, started: m.state_group_started, completed: m.state_group_completed, cancelled: m.state_group_cancelled };
	const groupName = (g: string) => groupNames[g]?.() ?? g;
	const canAdmin = $derived(project?.role === 'admin');
	const fail = (e: unknown, fallback: string) => toast.error(errorText(e, fallback));

	async function load() {
		try {
			project = await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}', { params: { path: { ws: slug, ref } } }));
			states = (await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/states', { params: { path: { ws: slug, ref } } }))).items;
			name = project.name;
			code = project.identifier;
			description = (project as Project & { description?: string }).description ?? '';
			labels = { ...(project.feature_labels ?? {}) };
			syncDetails(project);
			ok(client.GET('/api/v2/workspaces/{ws}/members', { params: { path: { ws: slug } } })).then((r) => (members = r.items)).catch(() => undefined);
		} catch (e) {
			error = e instanceof ApiError && e.status === 404 ? m.wi_error_not_found() : m.ps_error_load();
		}
	}
	onMount(load);

	async function save(changes: ProjectChanges, message = m.ps_saved()) {
		try {
			project = await ok(client.PATCH('/api/v2/workspaces/{ws}/projects/{ref}', { params: { path: { ws: slug, ref } }, body: changes }));
			await loadProjects(slug);
			toast.success(message);
		} catch (e) {
			fail(e, m.ps_error_save());
		}
	}

	const codeForm = createForm({
		schema: projectCode,
		values: () => ({ identifier: code }),
		fallback: m.ps_error_code(),
		submit: async (v) => {
			const p = await ok(client.PUT('/api/v2/workspaces/{ws}/projects/{ref}/identifier', { params: { path: { ws: slug, ref } }, body: { identifier: v.identifier } }));
			await loadProjects(slug);
			toast.success(m.ps_code_changed({ code: p.identifier }));
			goto(`/app/${slug}/projects/${p.identifier}/settings`, { replaceState: true });
			project = p;
		}
	});
	const generalForm = createForm({
		schema: projectGeneral,
		values: () => ({ name, description }),
		submit: async (v) => {
			await save({ name: v.name, description: v.description });
		}
	});

	const toggle = (f: string, on: boolean) => save({ features: { [f]: on } }, on ? m.ps_feature_on({ feature: featureName(f) }) : m.ps_feature_off({ feature: featureName(f) }));
	const relabel = (f: string) => save({ feature_labels: { [f]: labels[f] ?? '' } }, m.ps_name_saved());

	async function stateChange(s: StateRow, body: StateInput) {
		try {
			await ok(client.PATCH('/api/v2/workspaces/{ws}/projects/{ref}/states/{id}', { params: { path: { ws: slug, ref, id: s.id } }, body: body }));
		} catch (e) {
			fail(e, m.ps_error_state());
		}
		states = (await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/states', { params: { path: { ws: slug, ref } } }))).items;
	}
	const stateForm = createForm({
		schema: newStateSchema,
		values: () => ({ name: newState.name, group: newState.group, color: newState.color }),
		fallback: m.ps_error_add_state(),
		submit: async (v) => {
			await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/states', { params: { path: { ws: slug, ref } }, body: { name: v.name, state_group: v.group, color: v.color } }));
			newState.name = '';
			states = (await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/states', { params: { path: { ws: slug, ref } } }))).items;
		}
	});
	async function removeState(s: StateRow) {
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/states/{id}', { params: { path: { ws: slug, ref, id: s.id } } }));
			states = states.filter((x) => x.id !== s.id);
		} catch (e) {
			fail(e, m.ps_error_delete_state());
		}
	}
	async function archive() {
		if (!(await confirmDialog({ title: m.ps_confirm_archive({ name: project?.name ?? '' }), action: m.confirm_archive() }))) return;
		try {
			await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/archive', { params: { path: { ws: slug, ref } } }));
			await loadProjects(slug);
			goto(`/app/${slug}/projects`);
		} catch (e) {
			fail(e, m.ps_error_archive());
		}
	}
</script>

<div class="flex h-full flex-col">
	<div class="flex-1 overflow-y-auto">
		{#if error}
			<p class="p-6 text-sm" role="alert">{error}</p>
		{:else if project}
			<div class="mx-auto max-w-3xl space-y-10 px-6 py-8">
				{#if !canAdmin}<p class="rounded-md border bg-muted/40 px-3 py-2 text-sm text-muted-foreground">{m.ps_admins_only()}</p>{/if}

				<section aria-labelledby="general">
					<h2 id="general" class="mb-3 text-sm font-medium">{m.ps_general()}</h2>
					<div class="relative mb-5 h-44 overflow-hidden rounded-xl" style="background: {background(cover || coverOf(project))}" data-testid="project-banner">
						<div class="absolute inset-0 bg-gradient-to-t from-black/60 to-transparent"></div>
						<div class="absolute bottom-4 left-4 flex items-center gap-3 text-white">
							<span class="grid size-12 place-items-center rounded-lg bg-white/25 text-2xl backdrop-blur">{icon || project.identifier.slice(0, 1)}</span>
							<span><span class="block text-base font-semibold">{name}</span><span class="block text-xs opacity-90">{project.identifier} · {network === 'public' ? m.ps_network_public() : m.ps_network_private()}</span></span>
						</div>
						{#if canAdmin}
							<Popover.Root bind:open={pickingCover}>
								<Popover.Trigger class="absolute bottom-3 right-3 rounded-md bg-white/90 px-2 py-1 text-xs font-medium text-neutral-900 shadow-sm">{m.pj_change_cover()}</Popover.Trigger>
								<Popover.Content align="end" class="w-80 p-3">
									<p class="mb-2 text-sm font-medium">{m.pj_change_cover()}</p>
									<div class="grid grid-cols-4 gap-2" role="group" aria-label={m.pj_change_cover()}>
										{#each covers as c (c)}
											<button type="button" class="aspect-video rounded-md border-2 {(cover || coverOf(project)) === c ? 'border-foreground' : 'border-transparent'} hover:opacity-90" style="background: {background(c)}" aria-label={m.pj_cover({ name: c })} aria-pressed={(cover || coverOf(project)) === c} onclick={() => ((cover = c), (pickingCover = false))}></button>
										{/each}
									</div>
								</Popover.Content>
							</Popover.Root>
						{/if}
					</div>
					<form class="space-y-3" onsubmit={generalForm.submit} novalidate>
						<div>
							<Input {...generalForm.field('name')} aria-label={m.projects_name()} bind:value={name} disabled={!canAdmin} />
							<FieldError name="name" error={generalForm.errors.name} />
						</div>
						<textarea class="min-h-20 w-full rounded-md border bg-transparent p-3 text-sm" {...generalForm.field('description')} aria-label={m.ps_description()} placeholder={m.ps_description()} bind:value={description} disabled={!canAdmin}></textarea>
						<Button type="submit" size="sm" aria-busy={generalForm.busy} disabled={!canAdmin || generalForm.busy}>{m.ps_save()}</Button>
					</form>
					<form class="mt-6 grid gap-4 sm:grid-cols-2" onsubmit={saveDetails} aria-label={m.ps_update()} data-testid="project-details">
						<div class="relative flex flex-col gap-1.5 text-sm"><span class="font-medium">{m.ps_icon()}</span>
							<button type="button" class="grid size-9 place-items-center rounded-md border text-xl" disabled={!canAdmin} aria-label={m.pj_emoji()} onclick={() => (pickingIcon = !pickingIcon)}>{icon || '🙂'}</button>
							{#if pickingIcon}<div class="absolute left-0 top-16 z-20 grid w-72 grid-cols-8 gap-1 rounded-lg border bg-popover p-2 shadow-lg" role="listbox" aria-label={m.pj_emoji()}>{#each emojis as e (e)}<button type="button" class="grid size-8 place-items-center rounded hover:bg-foreground/10" onclick={() => ((icon = e), (pickingIcon = false))}>{e}</button>{/each}</div>{/if}</div>
						<label class="flex flex-col gap-1.5 text-sm"><span class="font-medium">{m.ps_lead()}</span><select class="h-9 rounded-md border bg-background px-2" disabled={!canAdmin} bind:value={lead}><option value="">{m.pj_no_lead_option()}</option>{#each members as u (u.user_id)}<option value={u.user_id}>{u.name || u.email}</option>{/each}</select></label>
						<label class="flex flex-col gap-1.5 text-sm"><span class="font-medium">{m.ps_network()}</span><select class="h-9 rounded-md border bg-background px-2" disabled={!canAdmin} bind:value={network}><option value="public">{m.ps_network_public()}</option><option value="private">{m.ps_network_private()}</option></select></label>
						<label class="flex flex-col gap-1.5 text-sm"><span class="font-medium">{m.ps_timezone()}</span><select class="h-9 rounded-md border bg-background px-2" disabled={!canAdmin} bind:value={timezone}>{#each zones as z (z)}<option value={z}>{z}</option>{/each}</select></label>
						<label class="flex flex-col gap-1.5 text-sm"><span class="font-medium">{m.ps_default_layout()}</span><select class="h-9 rounded-md border bg-background px-2" disabled={!canAdmin} bind:value={defaultLayout}><option value="list">{m.wi_layout_list()}</option><option value="board">{m.wi_layout_board()}</option><option value="table">{m.wi_layout_table()}</option><option value="calendar">{m.wi_layout_calendar()}</option><option value="timeline">{m.wi_layout_timeline()}</option></select><span class="text-xs text-muted-foreground">{m.ps_default_layout_note()}</span></label>
						<div class="flex items-center gap-3 sm:col-span-2"><Button type="submit" size="sm" disabled={!canAdmin || !dirty}>{m.ps_update()}</Button>{#if created}<span class="ml-auto text-xs italic text-muted-foreground">{m.ps_created_on({ date: created })}</span>{/if}</div>
					</form>
					<form class="mt-6 flex flex-wrap items-center gap-2" onsubmit={codeForm.submit} novalidate>
						<Input class="w-40" {...codeForm.field('identifier')} aria-label={m.projects_code()} maxlength={10} bind:value={code} disabled={!canAdmin} />
						<Button type="submit" size="sm" variant="outline" disabled={!canAdmin || code.toUpperCase() === project.identifier}>{m.ps_change_code()}</Button>
						<span class="text-xs text-muted-foreground">{m.ps_code_note()}</span>
						<div class="basis-full">
							<FieldError name="identifier" error={codeForm.errors.identifier} />
							{#if codeForm.formError && !codeForm.errors.identifier}<p class="text-sm text-destructive" role="alert">{codeForm.formError}</p>{/if}
						</div>
					</form>
				</section>

				<section aria-labelledby="features">
					<h2 id="features" class="mb-3 text-sm font-medium">{m.ps_features()}</h2>
					<ul class="divide-y rounded-lg border">
						{#each featureNames as f (f)}
							<li class="flex items-center gap-3 px-4 py-3 text-sm">
								<label class="flex flex-1 items-center gap-3">
									<input type="checkbox" role="switch" aria-label={m.ps_enable({ feature: featureName(f) })} checked={project.features?.[f] ?? false} disabled={!canAdmin} onchange={(e) => toggle(f, e.currentTarget.checked)} />
									<span class="capitalize">{featureName(f)}</span>
								</label>
								<Input class="h-8 w-40" aria-label={m.ps_name_for({ feature: featureName(f) })} placeholder={featureName(f)} bind:value={labels[f]} disabled={!canAdmin} onchange={() => relabel(f)} />
							</li>
						{/each}
					</ul>
					<p class="mt-2 text-xs text-muted-foreground">{m.ps_features_note()}</p>
				</section>

				<section aria-labelledby="states">
					<h2 id="states" class="mb-3 text-sm font-medium">{m.ps_states()}</h2>
					<ul class="divide-y rounded-lg border" data-testid="states">
						{#each states as s (s.id)}
							<li class="flex items-center gap-2 px-4 py-2 text-sm">
								<StateColorPicker value={s.color} label={m.ps_color_of({ name: s.name })} disabled={!canAdmin} onchange={(color) => stateChange(s, { color })} />
								<Input class="h-8 flex-1" aria-label={m.ps_name_of({ name: s.name })} value={s.name} disabled={!canAdmin} onchange={(e) => stateChange(s, { name: e.currentTarget.value })} />
								<select class="h-8 rounded-md border bg-background px-2 text-xs" aria-label={m.ps_group_of({ name: s.name })} value={s.state_group} disabled={!canAdmin} onchange={(e) => stateChange(s, { state_group: e.currentTarget.value as StateRow['state_group'] })}>
									{#each stateGroups as g (g)}<option value={g}>{groupName(g)}</option>{/each}
								</select>
								<label class="flex items-center gap-1 text-xs"><input type="radio" name="default-state" aria-label={m.ps_default_state({ name: s.name })} checked={s.is_default} disabled={!canAdmin} onchange={() => stateChange(s, { is_default: true })} /> {m.ps_default()}</label>
								<button class="text-xs text-muted-foreground hover:text-destructive disabled:opacity-40" disabled={!canAdmin || s.is_default} onclick={() => removeState(s)}>{m.ps_delete()}</button>
							</li>
						{/each}
					</ul>
					{#if canAdmin}
						<form class="mt-3 flex flex-wrap items-center gap-2" onsubmit={stateForm.submit} novalidate>
							<Input class="h-8 w-48" {...stateForm.field('name')} placeholder={m.ps_new_state()} aria-label={m.ps_new_state_name()} bind:value={newState.name} />
							<select class="h-8 rounded-md border bg-background px-2 text-xs" name="group" aria-label={m.ps_new_state_group()} bind:value={newState.group}>
								{#each stateGroups as g (g)}<option value={g}>{groupName(g)}</option>{/each}
							</select>
							<StateColorPicker value={newState.color} label={m.ps_new_state_color()} onchange={(color) => (newState.color = color)} />
							<Button type="submit" size="sm" variant="outline" aria-busy={stateForm.busy} disabled={stateForm.busy}>{m.ps_add_state()}</Button>
							<div class="basis-full">
								<FieldError name="name" error={stateForm.errors.name} />
								{#if stateForm.formError && !stateForm.errors.name}<p class="text-sm text-destructive" role="alert">{stateForm.formError}</p>{/if}
							</div>
						</form>
					{/if}
				</section>

				<LabelsManager {slug} {ref} canManage={canAdmin} />

				<WorkflowManager {slug} {ref} canManage={canAdmin} />

				<TypesManager {slug} {ref} canManage={canAdmin} />

				<EstimateManager {slug} {ref} canManage={canAdmin} />

				<TemplatesManager {slug} {ref} canManage={canAdmin} />

				{#if canAdmin}<a class="inline-block text-sm underline-offset-2 hover:underline" href="/app/{slug}/projects/{ref}/import">{m.imp_link()}</a>{/if}

				{#if canAdmin}<PublishSection {slug} {ref} />{/if}

				<section aria-labelledby="access">
					<h2 id="access" class="mb-3 text-sm font-medium">{m.ps_access()}</h2>
					<div class="flex items-center gap-3 text-sm">
						<select class="h-9 rounded-md border bg-background px-2" aria-label={m.projects_visibility()} value={project.visibility} disabled={!canAdmin} onchange={(e) => save({ visibility: e.currentTarget.value as Project['visibility'] }, m.ps_visibility_changed())}>
							<option value="public">{m.projects_public()}</option>
							<option value="private">{m.projects_private()}</option>
						</select>
					</div>
					{#if canAdmin}
						<div class="mt-6"><Button variant="outline" size="sm" onclick={archive}>{m.ps_archive()}</Button></div>
					{/if}
				</section>
			</div>
		{:else}
			<p class="p-6 text-sm text-muted-foreground">{m.common_loading()}</p>
		{/if}
	</div>
</div>

<svelte:head>
	<title>{m.title_project_settings()}</title>
</svelte:head>
