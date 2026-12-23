<script lang="ts">
	import { confirmDialog } from '#lib/confirm.svelte';
	import EmptyStep from '#lib/components/app/empty-step.svelte';
	import ListSkeleton from '#lib/components/list-skeleton.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { formatDate } from '#lib/priority';
	import { toast } from 'svelte-sonner';
	import type { components } from '#lib/api/schema';
	import ChevronDownIcon from '@lucide/svelte/icons/chevron-down';
	import XIcon from '@lucide/svelte/icons/x';

	type Release = components['schemas']['Release'];
	type Detail = components['schemas']['ReleaseDetail'];

	const slug = $derived(page.params.ws ?? '');
	const ref = $derived(page.params.ref ?? '');
	let items = $state<Release[]>([]);
	let loading = $state(true);
	let failed = $state('');
	let open = $state('');
	let detail = $state<Detail | null>(null);
	let name = $state('');
	let nameField = $state<HTMLInputElement>();
	let date = $state('');
	let nameError = $state('');
	let notes = $state('');
	let seq = $state('');
	let seqError = $state('');

	const path = (id: string) => ({ params: { path: { ws: slug, ref, id } } });
	async function load() {
		try {
			items = (await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/releases', { params: { path: { ws: slug, ref } } }))).items;
			failed = '';
		} catch (e) {
			failed = errorText(e, m.release_error());
		} finally {
			loading = false;
		}
	}
	$effect(() => {
		void slug;
		void ref;
		load();
	});
	async function show(id: string) {
		try {
			detail = await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/releases/{id}', path(id)));
			notes = detail.notes;
		} catch {
			detail = null;
		}
	}
	function toggle(id: string) {
		open = open === id ? '' : id;
		detail = null;
		seq = seqError = '';
		if (open) show(open);
	}
	async function create(e: Event) {
		e.preventDefault();
		nameError = '';
		if (!name.trim()) {
			nameError = m.release_name();
			return;
		}
		try {
			const made = await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/releases', { params: { path: { ws: slug, ref } }, body: { name, release_date: date } }));
			name = date = '';
			await load();
			open = made.id;
			show(made.id);
		} catch (err) {
			nameError = errorText(err, m.release_error_save());
		}
	}
	async function change(id: string, body: components['schemas']['ReleaseInput']) {
		try {
			detail = await ok(client.PATCH('/api/v2/workspaces/{ws}/projects/{ref}/releases/{id}', { ...path(id), body }));
			await load();
			toast.success(m.release_saved());
		} catch (err) {
			toast.error(errorText(err, m.release_error_save()));
		}
	}
	async function addItem(id: string, e: Event) {
		e.preventDefault();
		seqError = '';
		const n = Number.parseInt(seq.replace(/^.*-/, ''), 10);
		if (!n || n < 1) {
			seqError = m.release_bad_item();
			return;
		}
		try {
			await ok(client.PUT('/api/v2/workspaces/{ws}/projects/{ref}/releases/{id}/items/{seq}', { params: { path: { ws: slug, ref, id, seq: n } } }));
			seq = '';
			await show(id);
			await load();
		} catch {
			seqError = m.release_bad_item();
		}
	}
	async function removeItem(id: string, key: string) {
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/releases/{id}/items/{seq}', { params: { path: { ws: slug, ref, id, seq: Number.parseInt(key.replace(/^.*-/, ''), 10) } } }));
			await show(id);
			await load();
		} catch (err) {
			toast.error(errorText(err, m.release_error_save()));
		}
	}
	async function remove(r: Release) {
		if (!(await confirmDialog({ title: m.release_confirm_delete({ name: r.name }), action: m.confirm_delete() }))) return;
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/releases/{id}', path(r.id)));
			open = '';
			await load();
			toast.success(m.release_deleted());
		} catch (err) {
			toast.error(errorText(err, m.release_error_save()));
		}
	}
	const pct = (r: Release) => (r.items ? Math.round((r.completed / r.items) * 100) : 0);
</script>

<svelte:head><title>{m.nav_releases()}</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-4xl space-y-6 p-6">
		<h1 class="text-lg font-semibold">{m.nav_releases()}</h1>

		<form class="flex flex-wrap items-end gap-3 rounded-lg border p-3" onsubmit={create} aria-label={m.release_new()}>
			<label class="flex min-w-48 flex-1 flex-col gap-1 text-sm">
				<span class="text-muted-foreground">{m.release_name()}</span>
				<input bind:this={nameField} class="h-9 rounded-md border bg-background px-3" bind:value={name} maxlength="80" aria-invalid={nameError ? 'true' : undefined} />
			</label>
			<label class="flex flex-col gap-1 text-sm">
				<span class="text-muted-foreground">{m.release_date()}</span>
				<input type="date" class="h-9 rounded-md border bg-background px-2" bind:value={date} />
			</label>
			<button class="h-9 rounded-md bg-primary px-3 text-sm font-medium text-primary-foreground">{m.release_create()}</button>
			{#if nameError}<p role="alert" class="w-full text-sm text-destructive">{nameError}</p>{/if}
		</form>

		{#if loading}
			<ListSkeleton />
		{:else if failed}
			<p role="alert" class="text-sm">{failed}</p>
		{:else if items.length === 0}
			<EmptyStep text={m.release_none()} hint={m.release_none_hint()} label={m.release_first()} onclick={() => nameField?.focus()} />
		{:else}
			<ul class="space-y-3" data-testid="releases">
				{#each items as r (r.id)}
					<li class="rounded-lg border bg-card" aria-label={r.name}>
						<button class="flex w-full items-center gap-3 p-3 text-left" aria-expanded={open === r.id} onclick={() => toggle(r.id)}>
							<ChevronDownIcon class="size-4 shrink-0 text-muted-foreground transition-transform {open === r.id ? '' : '-rotate-90'}" />
							<span class="min-w-0 flex-1">
								<span class="block truncate font-medium">{r.name}</span>
								<span class="block text-xs text-muted-foreground" data-testid="rel-status">{r.status === 'released' ? m.release_released() : m.release_planned()}{#if r.release_date} · {formatDate(r.release_date)}{/if}</span>
							</span>
							<span class="w-36 shrink-0">
								<span class="block h-1.5 overflow-hidden rounded-full bg-foreground/10"><span class="block h-full bg-primary" style="width:{pct(r)}%"></span></span>
								<span class="mt-1 block text-xs text-muted-foreground">{m.release_count({ done: r.completed, total: r.items })}</span>
							</span>
						</button>
						{#if open === r.id && detail}
							<div class="space-y-5 border-t p-3">
								<button class="h-9 rounded-md border px-3 text-sm hover:bg-foreground/[.04]" onclick={() => change(r.id, { status: detail!.status === 'released' ? 'planned' : 'released' })}>{detail.status === 'released' ? m.release_mark_planned() : m.release_mark_released()}</button>

								<section class="space-y-2">
									<label class="block text-sm font-medium" for="notes-{r.id}">{m.release_notes()}</label>
									<textarea id="notes-{r.id}" class="min-h-24 w-full rounded-md border bg-background p-2 text-sm" bind:value={notes} maxlength="20000"></textarea>
									<button class="h-9 rounded-md border px-3 text-sm hover:bg-foreground/[.04]" onclick={() => change(r.id, { notes })}>{m.release_save_notes()}</button>
								</section>

								<section class="space-y-2" data-testid="rel-items">
									<h2 class="text-sm font-medium">{m.release_items()}</h2>
									{#if detail.work_items.length === 0}
										<p class="text-sm text-muted-foreground">{m.release_no_items()}</p>
									{:else}
										<ul class="divide-y rounded-md border">
											{#each detail.work_items as w (w.key)}
												<li class="flex items-center gap-3 px-3 py-1.5 text-sm">
													<span class="w-20 shrink-0 text-xs text-muted-foreground">{w.key}</span>
													<span class="min-w-0 flex-1 truncate">{w.title}</span>
													<button class="grid size-6 place-items-center rounded text-muted-foreground hover:bg-foreground/[.06]" aria-label={m.release_remove_item({ key: w.key })} onclick={() => removeItem(r.id, w.key)}><XIcon class="size-3.5" /></button>
												</li>
											{/each}
										</ul>
									{/if}
									<form class="flex flex-wrap items-center gap-2" onsubmit={(e) => addItem(r.id, e)}>
										<input class="h-9 w-44 rounded-md border bg-background px-3 text-sm" bind:value={seq} aria-label={m.release_add_item()} placeholder={m.release_add_placeholder()} aria-invalid={seqError ? 'true' : undefined} />
										<button class="h-9 rounded-md border px-3 text-sm hover:bg-foreground/[.04]">{m.release_add()}</button>
										{#if seqError}<p role="alert" class="w-full text-sm text-destructive">{seqError}</p>{/if}
									</form>
								</section>

								<button class="text-sm text-destructive hover:underline" onclick={() => remove(r)}>{m.release_delete()}</button>
							</div>
						{/if}
					</li>
				{/each}
			</ul>
		{/if}
	</div>
</div>
