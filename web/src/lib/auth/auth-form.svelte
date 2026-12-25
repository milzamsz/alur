<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { client, ok } from '#lib/api';
	import { onMount } from 'svelte';
	import { createForm } from '#lib/forms/form.svelte';
	import FieldError from '#lib/forms/field-error.svelte';
	import { signIn } from '#lib/forms/schemas';
	import { Button } from '#lib/components/ui/button';
	import { Input } from '#lib/components/ui/input';
	import KeyIcon from '@lucide/svelte/icons/key-round';
	import AlurLogo from './alur-logo.svelte';

	// Signing in and signing up are one flow: a link by email (or an identity provider) opens the account when there is none.
	// The two pages differ in what they say, and each points to the other.
	let { mode }: { mode: 'signin' | 'signup' } = $props();
	const up = $derived(mode === 'signup');

	let email = $state('');
	let sent = $state(false);
	const error = page.url.searchParams.get('error');
	const oauthFailed = error === 'oauth' ? m.auth_oauth_failed() : error === 'not_invited' ? m.auth_not_invited() : '';
	let inviteOnly = $state(false);
	let providers = $state<string[]>([]);
	const labels: Record<string, string> = { google: 'Google', github: 'GitHub' };
	const label = (p: string) => labels[p] ?? p.charAt(0).toUpperCase() + p.slice(1); // an identity provider of the deployment, such as Casdoor
	const linkSent = page.url.searchParams.get('notice') === 'link';

	onMount(async () => {
		try {
			const got = await ok(client.GET('/api/v2/auth/providers'));
			providers = got.items;
			inviteOnly = got.invite_only;
		} catch {
			providers = [];
		}
	});

	const form = createForm({
		schema: signIn,
		values: () => ({ email }),
		submit: async ({ email: address }) => {
			await ok(client.POST('/api/v2/auth/magic-link', { body: { email: address } }));
			sent = true;
		}
	});
</script>

<main class="grid min-h-screen place-items-center bg-background p-6">
	<div class="w-full max-w-[22.5rem]">
		<div class="mb-10 text-center"><AlurLogo class="text-[2rem]" /></div>
		{#if sent}
			<h1 class="text-xl font-semibold">{m.auth_check_title()}</h1>
			<p class="mt-2 text-sm text-muted-foreground" data-testid="sent">{m.auth_sent({ email })}</p>
		{:else}
			<h1 class="text-xl font-semibold leading-7">
				{up ? m.auth_up_title() : m.auth_in_title()}
				<span class="block text-muted-foreground">{up ? m.auth_up_subtitle() : m.auth_in_subtitle()}</span>
			</h1>
			{#if inviteOnly && up}<p class="mt-4 rounded-md border bg-muted/40 p-3 text-sm" role="status" data-testid="invite-only">{m.auth_invite_only()}</p>{/if}
			{#if linkSent}<p class="mt-4 rounded-md border bg-muted/40 p-3 text-sm" role="status" data-testid="link-sent">{m.auth_link_sent()}</p>{/if}
			{#if providers.length}
				<div class="mt-6 space-y-3">
					{#each providers as p (p)}
						<Button variant="outline" class="relative h-10 w-full justify-center" href="/api/v2/auth/{p}/start">
							<span class="absolute left-3 grid size-5 place-items-center" aria-hidden="true">
								{#if p === 'google'}
									<svg viewBox="0 0 24 24" class="size-4"><path fill="#4285F4" d="M23.5 12.27c0-.85-.08-1.67-.22-2.45H12v4.64h6.45a5.52 5.52 0 0 1-2.4 3.62v3h3.87c2.27-2.09 3.58-5.17 3.58-8.81z"/><path fill="#34A853" d="M12 24c3.24 0 5.95-1.08 7.93-2.91l-3.87-3c-1.07.72-2.45 1.15-4.06 1.15-3.12 0-5.77-2.11-6.71-4.95H1.3v3.1A12 12 0 0 0 12 24z"/><path fill="#FBBC05" d="M5.29 14.29a7.2 7.2 0 0 1 0-4.58v-3.1H1.3a12 12 0 0 0 0 10.78l3.99-3.1z"/><path fill="#EA4335" d="M12 4.75c1.76 0 3.34.61 4.58 1.8l3.43-3.43A11.5 11.5 0 0 0 12 0 12 12 0 0 0 1.3 6.61l3.99 3.1C6.23 6.86 8.88 4.75 12 4.75z"/></svg>
								{:else if p === 'github'}
									<svg viewBox="0 0 24 24" class="size-4" fill="currentColor"><path d="M12 .5a11.5 11.5 0 0 0-3.64 22.41c.58.1.79-.25.79-.56v-2c-3.2.7-3.88-1.37-3.88-1.37-.52-1.33-1.28-1.69-1.28-1.69-1.04-.71.08-.7.08-.7 1.16.08 1.77 1.19 1.77 1.19 1.03 1.76 2.7 1.25 3.36.96.1-.75.4-1.25.73-1.54-2.55-.29-5.24-1.28-5.24-5.69 0-1.26.45-2.28 1.19-3.09-.12-.29-.52-1.46.11-3.05 0 0 .97-.31 3.17 1.18a11 11 0 0 1 5.77 0c2.2-1.49 3.17-1.18 3.17-1.18.63 1.59.23 2.76.11 3.05.74.81 1.19 1.83 1.19 3.09 0 4.42-2.7 5.4-5.27 5.68.41.36.78 1.06.78 2.14v3.17c0 .31.21.67.8.56A11.5 11.5 0 0 0 12 .5z"/></svg>
								{:else}
									<KeyIcon class="size-4" />
								{/if}
							</span>
							{up ? m.auth_up_with({ provider: label(p) }) : m.auth_in_with({ provider: label(p) })}
						</Button>
					{/each}
				</div>
				<div class="my-5 flex items-center gap-3 text-xs text-muted-foreground"><span class="h-px flex-1 bg-border"></span>{m.auth_or()}<span class="h-px flex-1 bg-border"></span></div>
			{/if}
			<form class="space-y-3 {providers.length ? '' : 'mt-6'}" onsubmit={form.submit} novalidate>
				<div class="space-y-1.5">
					<label for="auth-email" class="text-sm font-medium">{m.auth_email_label()}</label>
					<Input id="auth-email" class="h-10" type="email" {...form.field('email')} placeholder={m.auth_email_placeholder()} autocomplete="email" bind:value={email} />
					<FieldError name="email" error={form.errors.email} />
				</div>
				{#if oauthFailed && !form.formError}<p class="text-sm text-destructive" role="alert">{oauthFailed}</p>{/if}
				{#if form.formError && !form.errors.email}<p class="text-sm text-destructive" role="alert">{form.formError}</p>{/if}
				<Button type="submit" class="h-10 w-full" aria-busy={form.busy} disabled={form.busy}>{form.busy ? m.auth_sending() : m.auth_continue_email()}</Button>
			</form>
			<p class="mt-5 text-center text-xs text-muted-foreground">{m.auth_no_password()}</p>
			<p class="mt-4 text-center text-sm text-muted-foreground">
				{#if up}{m.auth_have_account()} <a class="font-medium text-foreground underline underline-offset-4" href="/auth">{m.auth_in_link()}</a>
				{:else if !inviteOnly}{m.auth_new_here()} <a class="font-medium text-foreground underline underline-offset-4" href="/auth/signup">{m.auth_up_link()}</a>{/if}
			</p>
		{/if}
	</div>
</main>
