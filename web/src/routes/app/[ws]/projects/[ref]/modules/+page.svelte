<script lang="ts">
	import { confirmDialog } from '#lib/confirm.svelte';
	import EmptyStep from '#lib/components/app/empty-step.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { errorText } from '#lib/errors';
	import { ApiError, client, ok } from '#lib/api';
	import { moduleStatuses, type Module, type WorkItem } from '#lib/types';
	import { Button } from '#lib/components/ui/button';
	import { Input } from '#lib/components/ui/input';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { createForm } from '#lib/forms/form.svelte';
	import FieldError from '#lib/forms/field-error.svelte';
	import { newModule } from '#lib/forms/schemas';
	import UpdateCard from '#lib/update-card.svelte';
	import type { components } from '#lib/api/schema';

	const slug = $derived(page.params.ws ?? '');
	const ref = $derived(page.params.ref ?? '');
	const base = $derived(`/workspaces/${slug}/projects/${ref}`);

	let modules = $state<Module[]>([]);
	let items = $state<Record<string, WorkItem[]>>({});
	let open = $state<string | null>(null);
	let name = $state('');
	let nameField = $state<HTMLInputElement | null>(null);
	let error = $state('');
	let loading = $state(true);
	type Update = components['schemas']['ModuleUpdate'];
	let updates = $state<Record<string, Update[]>>({});
	let people = $state<Record<string, string>>({});
	let health = $state<Update['health']>('on_track');
	let updBody = $state('');
	let posting = $state(false);
	const author = (id: string) => people[id] ?? '';

	async function load() {
		try {
			const list = (await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/modules', { params: { path: { ws: slug, ref } } }))).items;
			modules = await Promise.all(list.map((mod) => ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/modules/{id}', { params: { path: { ws: slug, ref, id: mod.id } } }))));
		} catch (e) {
			error = e instanceof ApiError && e.status === 422 ? m.modules_off() : m.modules_error_load();
		} finally {
			loading = false;
		}
	}
	onMount(load);

	const fail = (e: unknown, fallback: string) => toast.error(errorText(e, fallback));

	const form = createForm({
		schema: newModule,
		values: () => ({ name }),
		fallback: m.modules_error_create(),
		submit: async (v) => {
			await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/modules', { params: { path: { ws: slug, ref } }, body: { name: v.name } }));
			name = '';
			await load();
		}
	});
	async function setStatus(mod: Module, status: Module['status']) {
		try {
			await ok(client.PATCH('/api/v2/workspaces/{ws}/projects/{ref}/modules/{id}', { params: { path: { ws: slug, ref, id: mod.id } }, body: { status } }));
		} catch (err) {
			fail(err, m.modules_error_status());
		}
		await load();
	}
	async function remove(mod: Module) {
		if (!(await confirmDialog({ title: m.modules_confirm_delete({ name: mod.name }), action: m.confirm_delete() }))) return;
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/modules/{id}', { params: { path: { ws: slug, ref, id: mod.id } } }));
		} catch (err) {
			fail(err, m.modules_error_delete());
		}
		await load();
	}
	async function loadUpdates(mod: Module) {
		try {
			updates[mod.id] = (await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/modules/{id}/updates', { params: { path: { ws: slug, ref, id: mod.id } } }))).items;
		} catch (e) {
			fail(e, m.upd_error_load());
		}
	}
	async function toggle(mod: Module) {
		open = open === mod.id ? null : mod.id;
		if (!open) return;
		if (!Object.keys(people).length) {
			try {
				people = Object.fromEntries((await ok(client.GET('/api/v2/workspaces/{ws}/members', { params: { path: { ws: slug } } }))).items.map((p) => [p.user_id, p.name || p.email]));
			} catch {
				/* a guest does not see the list: authors are then left unnamed */
			}
		}
		if (!items[mod.id]) items[mod.id] = (await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/work-items', { params: { path: { ws: slug, ref }, query: { module: mod.id } } }))).items;
		await loadUpdates(mod);
	}
	async function postUpdate(mod: Module, e: Event) {
		e.preventDefault();
		posting = true;
		try {
			await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/modules/{id}/updates', { params: { path: { ws: slug, ref, id: mod.id } }, body: { health, body: updBody.trim() } }));
			updBody = '';
			await loadUpdates(mod);
		} catch (err) {
			fail(err, m.upd_error_post());
		} finally {
			posting = false;
		}
	}
	const statusNames: Record<string, () => string> = { backlog: m.module_status_backlog, planned: m.module_status_planned, in_progress: m.module_status_in_progress, paused: m.module_status_paused, completed: m.module_status_completed, cancelled: m.module_status_cancelled };
	const statusName = (s: string) => statusNames[s]?.() ?? s.replace('_', ' ');
	const total = (mod: Module) => Object.values(mod.progress ?? {}).reduce((a, b) => a + b, 0);
	const pct = (mod: Module) => (total(mod) ? Math.round(((mod.progress?.completed ?? 0) / total(mod)) * 100) : 0);
</script>

<div class="flex h-full flex-col">
	<div class="flex-1 overflow-y-auto">
		{#if error}
			<p class="p-6 text-sm" role="alert">{error}</p>
		{:else}
			<div class="mx-auto max-w-3xl space-y-6 px-6 py-8">
				<form class="flex flex-wrap items-center gap-2" onsubmit={form.submit} novalidate>
					<Input bind:ref={nameField} class="w-64" {...form.field('name')} placeholder={m.modules_placeholder()} aria-label={m.modules_name_label()} bind:value={name} />
					<Button type="submit" aria-busy={form.busy} disabled={form.busy}>{m.modules_add()}</Button>
					<div class="basis-full">
						<FieldError name="name" error={form.errors.name} />
						{#if form.formError && !form.errors.name}<p class="text-sm text-destructive" role="alert">{form.formError}</p>{/if}
					</div>
				</form>
				<ul class="divide-y rounded-lg border" data-testid="modules">
					{#each modules as mod (mod.id)}
						<li>
							<div class="flex items-center gap-3 px-4 py-3 text-sm">
								<button class="min-w-0 flex-1 text-left font-medium" onclick={() => toggle(mod)} aria-expanded={open === mod.id}>{mod.name}</button>
								<span class="w-24" role="img" aria-label={m.progress_done({ percent: pct(mod) })}><span class="block h-1.5 overflow-hidden rounded bg-muted"><span class="block h-full bg-green-500" style="width:{pct(mod)}%"></span></span></span>
								<span class="w-12 text-right text-xs text-muted-foreground">{mod.progress?.completed ?? 0}/{total(mod)}</span>
								<select class="h-8 rounded-md border bg-background px-2 text-xs" aria-label={m.modules_status_of({ name: mod.name })} value={mod.status} onchange={(e) => setStatus(mod, e.currentTarget.value as Module['status'])}>
									{#each moduleStatuses as s (s)}<option value={s}>{statusName(s)}</option>{/each}
								</select>
								<button class="text-xs text-muted-foreground hover:text-destructive" onclick={() => remove(mod)}>{m.modules_delete()}</button>
							</div>
							{#if open === mod.id}
								<ul class="border-t bg-muted/20 px-4 py-2 text-sm">
									{#each items[mod.id] ?? [] as w (w.id)}
										<li class="py-1"><a class="hover:underline" href="/app/{slug}/projects/{ref}/work-items?peek={w.sequence}"><span class="text-xs text-muted-foreground">{w.identifier}</span> {w.title}</a></li>
									{:else}
										<li class="py-1 text-muted-foreground">{m.modules_no_items()}</li>
									{/each}
								</ul>
								<section class="border-t" aria-label={m.upd_title()}>
									<form class="flex flex-wrap items-start gap-2 px-4 py-3" onsubmit={(e) => postUpdate(mod, e)}>
										<select class="h-9 rounded-md border bg-background px-2 text-sm" aria-label={m.upd_health()} bind:value={health}>
											<option value="on_track">{m.upd_on_track()}</option>
											<option value="at_risk">{m.upd_at_risk()}</option>
											<option value="off_track">{m.upd_off_track()}</option>
										</select>
										<textarea class="min-h-9 min-w-48 flex-1 rounded-md border bg-transparent px-2 py-1.5 text-sm" rows="1" aria-label={m.upd_placeholder()} placeholder={m.upd_placeholder()} bind:value={updBody}></textarea>
										<Button type="submit" disabled={posting} aria-busy={posting}>{m.upd_post()}</Button>
									</form>
									<div class="divide-y border-t" data-testid="updates">
										{#each updates[mod.id] ?? [] as u (u.id)}
											<UpdateCard update={u} author={author(u.author_id)} />
										{:else}
											<p class="px-4 py-4 text-sm text-muted-foreground">{m.upd_none()}</p>
										{/each}
									</div>
								</section>
							{/if}
						</li>
					{:else}
						{#if !loading}<li><EmptyStep text={m.modules_none()} label={m.modules_first()} onclick={() => nameField?.focus()} /></li>{/if}
					{/each}
				</ul>
			</div>
		{/if}
	</div>
</div>

<svelte:head>
	<title>{m.title_modules()}</title>
</svelte:head>
