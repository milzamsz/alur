<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { errorText } from '#lib/errors';
	import { client, ok } from '#lib/api';
	import { session } from '#lib/session.svelte';
	import { deviceName } from '#lib/device';
	import { Button } from '#lib/components/ui/button';
	import { Input } from '#lib/components/ui/input';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import type { components } from '#lib/api/schema';

	type Session = components['schemas']['SessionInfo'];
	let name = $state(session.me?.name ?? '');
	let busy = $state(false);
	let sessions = $state<Session[]>([]);

	async function save(e: Event) {
		e.preventDefault();
		const next = name.trim();
		if (!next || busy) return;
		busy = true;
		try {
			const r = await ok(client.PATCH('/api/v2/account', { body: { name: next } }));
			if (session.me) session.me.name = r.name;
			name = r.name;
			toast.success(m.acct_saved());
		} catch (err) {
			toast.error(errorText(err, m.acct_error()));
		} finally {
			busy = false;
		}
	}
	async function load() {
		try {
			sessions = (await ok(client.GET('/api/v2/account/sessions'))).items;
		} catch (e) {
			toast.error(errorText(e, m.acct_error_sessions()));
		}
	}
	onMount(load);
	async function signOut(s: Session) {
		try {
			await ok(client.DELETE('/api/v2/account/sessions/{id}', { params: { path: { id: s.id } } }));
			toast.success(m.acct_signed_out());
			await load();
		} catch (e) {
			toast.error(errorText(e, m.acct_error_revoke()));
		}
	}
	const label = (ua: string) => {
		const d = deviceName(ua);
		return d.browser && d.system ? m.acct_on({ browser: d.browser, system: d.system }) : d.browser || d.system || m.acct_unknown();
	};
	const when = (iso: string) => new Date(iso).toLocaleString(getLocale(), { dateStyle: 'medium', timeStyle: 'short' });
</script>

<div class="flex h-full flex-col">
	<header class="flex h-12 shrink-0 items-center border-b px-4 text-sm font-medium">{m.acct_title()}</header>
	<div class="flex-1 overflow-y-auto">
		<div class="mx-auto max-w-2xl space-y-10 px-6 py-8">
			<section class="space-y-3">
				<form class="space-y-2" onsubmit={save}>
					<label for="acct-name" class="text-sm font-medium">{m.acct_name()}</label>
					<div class="flex gap-2">
						<Input id="acct-name" class="max-w-sm" maxlength={80} bind:value={name} />
						<Button type="submit" disabled={busy || !name.trim() || name.trim() === session.me?.name} aria-busy={busy}>{m.acct_save()}</Button>
					</div>
					<p class="text-xs text-muted-foreground">{m.acct_name_hint()}</p>
				</form>
				<div>
					<div class="text-sm font-medium">{m.acct_email()}</div>
					<div class="text-sm text-muted-foreground" data-testid="email">{session.me?.email}</div>
				</div>
			</section>

			<section class="space-y-3">
				<h2 class="text-sm font-medium">{m.acct_sessions()}</h2>
				<ul class="divide-y rounded-lg border" data-testid="sessions">
					{#each sessions as s (s.id)}
						<li class="flex flex-wrap items-center gap-x-3 gap-y-1 px-4 py-3 text-sm">
							<span class="font-medium">{label(s.user_agent)}</span>
							{#if s.current}<span class="rounded bg-primary px-1.5 py-0.5 text-[10px] font-medium text-primary-foreground">{m.acct_this_device()}</span>{/if}
							<span class="text-xs text-muted-foreground">{m.acct_last_active({ date: when(s.last_seen_at) })}</span>
							{#if !s.current}
								<button class="ml-auto text-xs text-muted-foreground hover:text-destructive" aria-label={m.acct_sign_out_device({ device: label(s.user_agent) })} onclick={() => signOut(s)}>{m.acct_sign_out()}</button>
							{/if}
						</li>
					{/each}
				</ul>
			</section>
		</div>
	</div>
</div>

<svelte:head>
	<title>{m.acct_title()}</title>
</svelte:head>
