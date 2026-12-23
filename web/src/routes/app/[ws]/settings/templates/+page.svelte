<script lang="ts">
	import { confirmDialog } from '#lib/confirm.svelte';
	import XIcon from '@lucide/svelte/icons/x';
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { client, ApiError, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { session } from '#lib/session.svelte';
	import { priorities } from '#lib/types';
	import { priorityLabel } from '#lib/priority';
	import { covers } from '#lib/projects/covers';
	import { toast } from 'svelte-sonner';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu';
	import * as Dialog from '#lib/components/ui/dialog';
	import ChevronIcon from '@lucide/svelte/icons/chevron-down';
	import ShapesIcon from '@lucide/svelte/icons/shapes';
	import type { components } from '#lib/api/schema';

	type Tpl = components['schemas']['WorkspaceTemplate'];
	type Kind = Tpl['kind'];
	const slug = $derived(page.params.ws ?? '');
	const staff = $derived(['owner', 'admin'].includes(session.workspaces.find((w) => w.slug === slug)?.role ?? ''));
	const featureKeys = ['views', 'pages', 'cycles', 'modules', 'intake', 'milestones', 'releases', 'time'];
	let items = $state<Tpl[]>([]);
	let loaded = $state(false);

	// the dialog: one form for the three kinds, showing the fields of the kind
	let open = $state(false);
	let editing = $state<Tpl | null>(null);
	let kind = $state<Kind>('project');
	let name = $state('');
	let blurb = $state('');
	let f = $state({ description: '', icon: '', visibility: 'public', cover: '', labels: '', title: '', content: '', priority: 'none' });
	let on = $state<Record<string, boolean>>({});
	let error = $state('');

	async function load() {
		try {
			items = (await ok(client.GET('/api/v2/workspaces/{ws}/templates', { params: { path: { ws: slug } } }))).items;
		} catch {
			items = [];
		} finally {
			loaded = true;
		}
	}
	$effect(() => {
		slug;
		load();
	});
	const str = (d: Record<string, unknown>, k: string) => (typeof d[k] === 'string' ? (d[k] as string) : '');

	function start(k: Kind, t: Tpl | null = null) {
		kind = k;
		editing = t;
		const d = (t?.data ?? {}) as Record<string, unknown>;
		name = t?.name ?? '';
		blurb = t?.description ?? '';
		f = { description: str(d, 'description'), icon: str(d, 'icon'), visibility: str(d, 'visibility') || 'public', cover: str(d, 'cover'), labels: Array.isArray(d.labels) ? (d.labels as string[]).join(', ') : '', title: str(d, 'title'), content: str(d, 'content'), priority: str(d, 'priority') || 'none' };
		on = { ...((d.features as Record<string, boolean>) ?? {}) };
		error = '';
		open = true;
	}
	function data(): Record<string, unknown> {
		if (kind === 'project') {
			return { ...(f.description && { description: f.description }), ...(f.icon && { icon: f.icon }), visibility: f.visibility, ...(f.cover && { cover: f.cover }), features: on, labels: f.labels.split(',').map((x) => x.trim()).filter(Boolean) };
		}
		if (kind === 'work_item') return { title: f.title, description: f.description, priority: f.priority };
		return { title: f.title, content: f.content };
	}
	async function save(e: Event) {
		e.preventDefault();
		error = '';
		const body = { kind, name, description: blurb, data: data() };
		try {
			if (editing) await ok(client.PUT('/api/v2/workspaces/{ws}/templates/{id}', { params: { path: { ws: slug, id: editing.id } }, body }));
			else await ok(client.POST('/api/v2/workspaces/{ws}/templates', { params: { path: { ws: slug } }, body }));
			open = false;
			toast.success(m.tp_saved());
			await load();
		} catch (err) {
			error = err instanceof ApiError && err.status === 409 ? m.tp_taken() : errorText(err, m.tp_error());
		}
	}
	async function remove(t: Tpl) {
		if (!(await confirmDialog({ title: m.tp_confirm_delete({ name: t.name }), action: m.confirm_delete() }))) return;
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/templates/{id}', { params: { path: { ws: slug, id: t.id } } }));
			await load();
		} catch (err) {
			toast.error(errorText(err, m.tp_error()));
		}
	}
	const groups = $derived([
		{ kind: 'project' as Kind, label: m.tp_project() },
		{ kind: 'work_item' as Kind, label: m.tp_work_item() },
		{ kind: 'page' as Kind, label: m.tp_page() }
	]);
	const heading = $derived(editing ? m.tp_edit() : kind === 'project' ? m.tp_new_project() : kind === 'work_item' ? m.tp_new_work_item() : m.tp_new_page());
	const field = 'w-full rounded-md border bg-background px-3 text-sm';
</script>

<svelte:head><title>{m.tp_title()}</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-3xl space-y-5 px-6 py-8">
		<div class="flex items-start gap-3">
			<div class="min-w-0 flex-1">
				<h1 class="text-xl font-semibold">{m.tp_title()}</h1>
				<p class="mt-1 text-sm text-muted-foreground">{staff ? m.tp_hint() : m.tp_admin_only()}</p>
			</div>
			{#if staff}
				<DropdownMenu.Root>
					<DropdownMenu.Trigger class="flex h-9 items-center gap-1.5 rounded-md bg-primary px-3 text-sm font-medium text-primary-foreground" data-testid="template-create">{m.tp_create()} <ChevronIcon class="size-4" /></DropdownMenu.Trigger>
					<DropdownMenu.Content align="end" class="w-48">
						<DropdownMenu.Item onclick={() => start('project')}>{m.tp_project()}</DropdownMenu.Item>
						<DropdownMenu.Item onclick={() => start('work_item')}>{m.tp_work_item()}</DropdownMenu.Item>
						<DropdownMenu.Item onclick={() => start('page')}>{m.tp_page()}</DropdownMenu.Item>
					</DropdownMenu.Content>
				</DropdownMenu.Root>
			{/if}
		</div>
		{#if loaded && items.length === 0}
			<div class="rounded-lg border p-12 text-center"><ShapesIcon class="mx-auto mb-3 size-8 text-muted-foreground" /><p class="text-sm font-medium">{m.tp_none()}</p><p class="mx-auto mt-1 max-w-md text-sm text-muted-foreground">{m.tp_none_hint()}</p></div>
		{:else}
			<div class="space-y-6" data-testid="templates">
				{#each groups as g (g.kind)}
					{@const list = items.filter((t) => t.kind === g.kind)}
					{#if list.length}
						<section>
							<h2 class="mb-2 text-sm font-medium text-muted-foreground">{g.label}</h2>
							<ul class="divide-y rounded-lg border">
								{#each list as t (t.id)}
									<li class="flex items-center gap-3 px-4 py-3">
										<span class="min-w-0 flex-1"><span class="block text-sm font-medium">{t.name}</span>{#if t.description}<span class="block truncate text-xs text-muted-foreground">{t.description}</span>{/if}</span>
										{#if staff}
											<button class="text-xs hover:underline" aria-label="{m.tp_edit_button()} {t.name}" onclick={() => start(t.kind, t)}>{m.tp_edit_button()}</button>
											<button class="text-xs text-destructive hover:underline" aria-label={m.tp_delete({ name: t.name })} onclick={() => remove(t)}><XIcon class="size-3.5" aria-hidden="true" /></button>
										{/if}
									</li>
								{/each}
							</ul>
						</section>
					{/if}
				{/each}
			</div>
		{/if}
	</div>
</div>

<Dialog.Root bind:open>
	<Dialog.Content class="max-h-[90vh] max-w-lg overflow-y-auto">
		<Dialog.Title>{heading}</Dialog.Title>
		<Dialog.Description class="sr-only">{m.tp_hint()}</Dialog.Description>
		<form class="space-y-3 text-sm" onsubmit={save} aria-label={heading}>
			<label class="flex flex-col gap-1"><span class="font-medium">{m.tp_name()}</span><input class="{field} h-9" bind:value={name} maxlength="80" required /></label>
			<label class="flex flex-col gap-1"><span class="font-medium">{m.tp_description()}</span><input class="{field} h-9" bind:value={blurb} maxlength="300" /></label>
			{#if kind === 'project'}
				<label class="flex flex-col gap-1"><span class="font-medium">{m.tp_f_description()}</span><textarea class="{field} min-h-20 py-2" bind:value={f.description} maxlength="5000"></textarea></label>
				<div class="grid grid-cols-3 gap-2">
					<label class="flex flex-col gap-1"><span class="font-medium">{m.tp_f_icon()}</span><input class="{field} h-9" bind:value={f.icon} maxlength="8" /></label>
					<label class="flex flex-col gap-1"><span class="font-medium">{m.tp_f_visibility()}</span><select class="{field} h-9" bind:value={f.visibility}><option value="public">{m.tp_public()}</option><option value="private">{m.tp_private()}</option></select></label>
					<label class="flex flex-col gap-1"><span class="font-medium">{m.tp_f_cover()}</span><select class="{field} h-9" bind:value={f.cover}><option value="">{m.tp_cover_auto()}</option>{#each covers as c (c)}<option value={c}>{c}</option>{/each}</select></label>
				</div>
				<fieldset class="space-y-1"><legend class="font-medium">{m.tp_f_features()}</legend><div class="flex flex-wrap gap-x-4 gap-y-1">{#each featureKeys as k (k)}<label class="flex items-center gap-1.5"><input type="checkbox" checked={on[k] ?? false} onchange={(e) => (on[k] = e.currentTarget.checked)} /> {k}</label>{/each}</div></fieldset>
				<label class="flex flex-col gap-1"><span class="font-medium">{m.tp_f_labels()}</span><span class="text-xs text-muted-foreground">{m.tp_f_labels_hint()}</span><input class="{field} h-9" bind:value={f.labels} /></label>
			{:else if kind === 'work_item'}
				<label class="flex flex-col gap-1"><span class="font-medium">{m.tp_f_title()}</span><input class="{field} h-9" bind:value={f.title} maxlength="200" /></label>
				<label class="flex flex-col gap-1"><span class="font-medium">{m.tp_f_item_description()}</span><textarea class="{field} min-h-24 py-2" bind:value={f.description}></textarea></label>
				<label class="flex flex-col gap-1"><span class="font-medium">{m.tp_f_priority()}</span><select class="{field} h-9" bind:value={f.priority}>{#each priorities as p (p)}<option value={p}>{priorityLabel[p]}</option>{/each}</select></label>
			{:else}
				<label class="flex flex-col gap-1"><span class="font-medium">{m.tp_f_title()}</span><input class="{field} h-9" bind:value={f.title} maxlength="200" /></label>
				<label class="flex flex-col gap-1"><span class="font-medium">{m.tp_f_content()}</span><textarea class="{field} min-h-40 py-2 font-mono" bind:value={f.content}></textarea></label>
			{/if}
			{#if error}<p role="alert" class="text-destructive">{error}</p>{/if}
			<div class="flex justify-end gap-2 border-t pt-3"><button type="button" class="h-9 rounded-md px-3 hover:bg-foreground/5" onclick={() => (open = false)}>{m.tp_cancel()}</button><button class="h-9 rounded-md bg-primary px-4 text-primary-foreground">{m.tp_save()}</button></div>
		</form>
	</Dialog.Content>
</Dialog.Root>
