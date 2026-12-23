<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { goto } from '$app/navigation';
	import { client, ok, setCsrfToken } from '#lib/api';
	import { session } from '#lib/session.svelte';
	import { getLocale, locales, setLocale } from '#lib/paraglide/runtime.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu';

	let { slug }: { slug: string } = $props();
	// Each language is named in itself, so a person can find theirs whichever language the page is in.
	const languageNames: Record<string, string> = { en: 'English', id: 'Bahasa Indonesia' };
	const initial = (s: string) => (s.trim()[0] ?? '?').toUpperCase();

	async function logout() {
		await ok(client.POST('/api/v2/auth/logout'));
		setCsrfToken('');
		session.me = null;
		goto('/auth');
	}
</script>

<DropdownMenu.Root>
	<DropdownMenu.Trigger class="grid size-9 place-items-center rounded-full bg-primary text-sm font-medium text-primary-foreground hover:opacity-90" aria-label={m.topbar_account()}>
		{initial(session.me?.name || session.me?.email || '?')}
	</DropdownMenu.Trigger>
	<DropdownMenu.Content align="start" side="right" class="w-56">
		<DropdownMenu.Label class="truncate font-normal text-muted-foreground">{session.me?.name || session.me?.email}</DropdownMenu.Label>
		{#if session.me?.name}<DropdownMenu.Label class="-mt-2 truncate text-xs font-normal text-muted-foreground">{session.me?.email}</DropdownMenu.Label>{/if}
		<DropdownMenu.Separator />
		<DropdownMenu.Item onclick={() => goto(`/app/${slug}/account`)}>{m.acct_menu()}</DropdownMenu.Item>
		<DropdownMenu.Separator />
		<DropdownMenu.Label class="text-xs font-normal text-muted-foreground">{m.topbar_language()}</DropdownMenu.Label>
		{#each locales as l (l)}
			<DropdownMenu.Item onclick={() => setLocale(l)} aria-current={l === getLocale() ? 'true' : undefined}>
				{languageNames[l] ?? l}{l === getLocale() ? ' ✓' : ''}
			</DropdownMenu.Item>
		{/each}
		<DropdownMenu.Separator />
		<DropdownMenu.Item onclick={logout}>{m.topbar_sign_out()}</DropdownMenu.Item>
	</DropdownMenu.Content>
</DropdownMenu.Root>
