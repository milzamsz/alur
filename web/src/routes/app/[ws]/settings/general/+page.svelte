<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { errorText } from '#lib/errors';
	import { client, ok } from '#lib/api';
	import { session, loadSession } from '#lib/session.svelte';
	import { Button } from '#lib/components/ui/button';
	import { Input } from '#lib/components/ui/input';
	import * as Dialog from '#lib/components/ui/dialog';
	import { goto } from '$app/navigation';
	import TriangleAlertIcon from '@lucide/svelte/icons/triangle-alert';
	import { toast } from 'svelte-sonner';
	import { emojis } from '#lib/projects/emojis';
	import { logoColors, markClass } from '#lib/workspace-logo';
	import WorkspaceMark from '#lib/shell/workspace-mark.svelte';

	const slug = $derived(page.params.ws ?? '');
	const me = $derived(session.workspaces.find((w) => w.slug === slug));
	const canManage = $derived(me?.role === 'owner' || me?.role === 'admin');
	let name = $state('');
	let busy = $state(false);
	let timezone = $state('UTC');
	let size = $state('');
	let saved = $state({ timezone: 'UTC', size: '' });
	const zones = (() => {
		try {
			return (Intl as unknown as { supportedValuesOf: (k: string) => string[] }).supportedValuesOf('timeZone');
		} catch {
			return ['UTC'];
		}
	})();
	const sizes = $derived([
		['', m.gen_size_none()],
		['just-me', m.gen_size_me()],
		['2-10', m.gen_size_2()],
		['11-50', m.gen_size_11()],
		['51-200', m.gen_size_51()],
		['201-500', m.gen_size_201()],
		['500+', m.gen_size_500()]
	]);
	$effect(() => {
		slug;
		ok(client.GET('/api/v2/workspaces/{ws}/profile', { params: { path: { ws: slug } } }))
			.then((r) => {
				timezone = r.timezone;
				size = r.company_size;
				logo = { logo_emoji: r.logo_emoji, logo_color: r.logo_color };
				savedLogo = { ...logo };
				saved = { timezone: r.timezone, size: r.company_size };
			})
			.catch(() => undefined);
	});
	// The logo is changed elsewhere; saving the time zone sends it back unchanged.
	let logo = $state<{ logo_emoji: string; logo_color: string }>({ logo_emoji: '', logo_color: '' });
	let savedLogo = $state({ logo_emoji: '', logo_color: '' });
	async function saveProfile(e: Event) {
		e.preventDefault();
		try {
			const r = await ok(client.PUT('/api/v2/workspaces/{ws}/profile', { params: { path: { ws: slug } }, body: { timezone, company_size: size as '', logo_emoji: logo.logo_emoji, logo_color: logo.logo_color as '' } }));
			saved = { timezone: r.timezone, size: r.company_size };
			savedLogo = { logo_emoji: r.logo_emoji, logo_color: r.logo_color };
			const mine = session.workspaces.find((w) => w.slug === slug);
			if (mine) Object.assign(mine, { logo_emoji: r.logo_emoji, logo_color: r.logo_color });
			toast.success(m.gen_saved());
		} catch (err) {
			toast.error(errorText(err, m.gen_error()));
		}
	}
	const isOwner = $derived(me?.role === 'owner');
	let delOpen = $state(false);
	let delText = $state('');
	let deleting = $state(false);
	$effect(() => {
		if (!delOpen) delText = '';
	});
	async function removeWorkspace(e: Event) {
		e.preventDefault();
		if (!me || delText.trim() !== me.name || deleting) return;
		deleting = true;
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}', { params: { path: { ws: slug } }, body: { confirm: delText.trim() } }));
			delOpen = false;
			toast.success(m.gen_delete_done());
			await loadSession();
			const next = session.workspaces[0];
			await goto(next ? `/app/${next.slug}` : '/workspaces/new');
		} catch (err) {
			toast.error(errorText(err, m.gen_delete_error()));
		} finally {
			deleting = false;
		}
	}
	$effect(() => {
		name = me?.name ?? '';
	});

	async function save(e: Event) {
		e.preventDefault();
		const next = name.trim();
		if (!next || busy) return;
		busy = true;
		try {
			await ok(client.PATCH('/api/v2/workspaces/{ws}', { params: { path: { ws: slug } }, body: { name: next } }));
			if (me) me.name = next;
			toast.success(m.set_general_saved());
		} catch (err) {
			toast.error(errorText(err, m.set_general_error()));
		} finally {
			busy = false;
		}
	}
</script>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-2xl space-y-6 px-6 py-8">
		<section>
			<h1 class="mb-3 text-sm font-medium">{m.set_general_title()}</h1>
			<form class="flex gap-2" onsubmit={save}>
				<Input class="max-w-sm" aria-label={m.set_general_title()} maxlength={80} disabled={!canManage} bind:value={name} />
				<Button type="submit" disabled={!canManage || busy || !name.trim() || name.trim() === me?.name} aria-busy={busy}>{m.set_general_save()}</Button>
			</form>
			<p class="mt-2 text-xs text-muted-foreground">{canManage ? m.set_general_hint() : m.set_admin_only()}</p>
		</section>
		<section class="flex flex-col gap-2" data-testid="workspace-logo" aria-label={m.gen_logo()}>
			<h2 class="text-sm font-medium">{m.gen_logo()}</h2>
			<div class="flex items-center gap-3">
				<WorkspaceMark name={me?.name ?? slug} emoji={logo.logo_emoji} color={logo.logo_color} size="size-10" />
				<p class="text-xs text-muted-foreground">{m.gen_logo_hint()}</p>
			</div>
			<div class="flex flex-wrap gap-1.5" role="radiogroup" aria-label={m.gen_logo_color()}>
				{#each logoColors as c (c)}
					<button type="button" role="radio" aria-checked={logo.logo_color === c} aria-label={c} disabled={!canManage} class="size-6 rounded-full ring-offset-2 ring-offset-background {markClass(c)} {logo.logo_color === c ? 'ring-2 ring-foreground' : ''}" onclick={() => (logo.logo_color = c)}></button>
				{/each}
			</div>
			<div class="flex flex-wrap gap-1" role="radiogroup" aria-label={m.gen_logo_emoji()}>
				<button type="button" role="radio" aria-checked={logo.logo_emoji === ''} disabled={!canManage} class="h-8 rounded-md border px-2 text-xs {logo.logo_emoji === '' ? 'bg-accent' : ''}" onclick={() => (logo.logo_emoji = '')}>{m.gen_logo_letter()}</button>
				{#each emojis as e (e)}
					<button type="button" role="radio" aria-checked={logo.logo_emoji === e} aria-label={e} disabled={!canManage} class="grid size-8 place-items-center rounded-md border text-base {logo.logo_emoji === e ? 'bg-accent' : ''}" onclick={() => (logo.logo_emoji = e)}>{e}</button>
				{/each}
			</div>
		</section>
		<form class="grid gap-4 sm:grid-cols-2" onsubmit={saveProfile} aria-label={m.gen_timezone()} data-testid="workspace-profile">
			<label class="flex flex-col gap-1.5 text-sm"><span class="font-medium">{m.gen_url()}</span><input class="h-9 rounded-md border bg-muted/40 px-3 text-muted-foreground" readonly value="{typeof location === 'undefined' ? '' : location.host}/app/{slug}" /></label>
			<label class="flex flex-col gap-1.5 text-sm"><span class="font-medium">{m.gen_size()}</span><select class="h-9 rounded-md border bg-background px-2" disabled={!canManage} bind:value={size}>{#each sizes as [v, label] (v)}<option value={v}>{label}</option>{/each}</select></label>
			<label class="flex flex-col gap-1.5 text-sm sm:col-start-2"><span class="font-medium">{m.gen_timezone()}</span><select class="h-9 rounded-md border bg-background px-2" disabled={!canManage} bind:value={timezone}>{#each zones as z (z)}<option value={z}>{z}</option>{/each}</select></label>
			<div class="sm:col-span-2"><Button type="submit" disabled={!canManage || (timezone === saved.timezone && size === saved.size && logo.logo_emoji === savedLogo.logo_emoji && logo.logo_color === savedLogo.logo_color)}>{m.gen_update()}</Button></div>
		</form>
		<section class="flex items-center justify-between gap-4 rounded-lg border p-4" data-testid="workspace-delete" aria-label={m.gen_delete_title()}>
			<div class="min-w-0">
				<h2 class="text-sm font-medium">{m.gen_delete_title()}</h2>
				<p class="mt-1 text-xs text-muted-foreground">{isOwner ? m.gen_delete_hint() : m.gen_delete_owner_only()}</p>
			</div>
			{#if isOwner}
				<Button variant="outline" size="sm" class="shrink-0 border-destructive/40 text-destructive dark:text-red-300 hover:bg-destructive/10 hover:text-destructive dark:hover:text-red-300" onclick={() => (delOpen = true)} data-testid="workspace-delete-open">{m.gen_delete_button()}</Button>
			{/if}
		</section>
	</div>
</div>

<Dialog.Root bind:open={delOpen}>
	<Dialog.Content data-testid="workspace-delete-dialog">
		<form class="flex flex-col gap-4" onsubmit={removeWorkspace}>
			<Dialog.Header>
				<div class="mb-1 grid size-10 place-items-center rounded-lg bg-destructive/10 text-destructive"><TriangleAlertIcon aria-hidden="true" class="size-5" /></div>
				<Dialog.Title>{m.gen_delete_dialog_title({ name: me?.name ?? slug })}</Dialog.Title>
				<Dialog.Description>{m.gen_delete_dialog_body()}</Dialog.Description>
			</Dialog.Header>
			<label class="flex flex-col gap-1.5 text-sm">
				<span>{m.gen_delete_type()}<span class="text-destructive" aria-hidden="true">*</span></span>
				<Input placeholder={me?.name ?? ''} autocomplete="off" required bind:value={delText} data-testid="workspace-delete-input" />
			</label>
			<Dialog.Footer>
				<Button type="button" variant="outline" onclick={() => (delOpen = false)}>{m.cw_cancel()}</Button>
				<Button type="submit" variant="destructive" disabled={delText.trim() !== me?.name || deleting} aria-busy={deleting} data-testid="workspace-delete-confirm">{m.gen_delete_confirm()}</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>

<svelte:head>
	<title>{m.set_general()}</title>
</svelte:head>
