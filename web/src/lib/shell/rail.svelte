<script lang="ts">
		import { page } from '$app/state';
	import BriefcaseIcon from '@lucide/svelte/icons/briefcase';
	import BookOpenIcon from '@lucide/svelte/icons/book-open';
	import SettingsIcon from '@lucide/svelte/icons/settings';
	import KeyboardIcon from '@lucide/svelte/icons/keyboard';
	import AccountMenu from './account-menu.svelte';
	import { m } from '#lib/paraglide/messages.js';

	let { slug, onhelp }: { slug: string; onhelp: () => void } = $props();
	const apps = $derived([
		{ id: 'work', label: 'Work', href: `/app/${slug}`, icon: BriefcaseIcon, match: (p: string) => !/\/(wiki|settings)(\/|$)/.test(p) },
		{ id: 'wiki', label: 'Wiki', href: `/app/${slug}/wiki`, icon: BookOpenIcon, match: (p: string) => /\/wiki(\/|$)/.test(p) }
	]);
	const settings = $derived({ href: `/app/${slug}/settings`, active: /\/settings(\/|$)/.test(page.url.pathname) });
</script>

<nav aria-label="Apps" class="flex w-[60px] shrink-0 flex-col items-center gap-1 py-3">
	{#each apps as app (app.id)}
		{@const active = app.match(page.url.pathname)}
		<a
			href={app.href}
			aria-current={active ? 'page' : undefined}
			class="flex w-12 flex-col items-center gap-0.5 rounded-lg py-2 text-[11px] hover:bg-foreground/5 {active ? 'bg-foreground/[.07] font-medium text-foreground' : 'text-muted-foreground'}"
		>
			<app.icon class="size-5" />
			{app.label}
		</a>
	{/each}
	<div class="my-2 h-px w-8 bg-border"></div>
	<a
		href={settings.href}
		data-tour="settings"
		aria-current={settings.active ? 'page' : undefined}
		class="flex w-12 flex-col items-center gap-0.5 rounded-lg py-2 text-[11px] hover:bg-foreground/5 {settings.active ? 'bg-foreground/[.07] font-medium text-foreground' : 'text-muted-foreground'}"
	>
		<SettingsIcon class="size-5" />
		Settings
	</a>
	<div class="mt-auto flex flex-col items-center gap-2">
		<button type="button" class="grid size-9 place-items-center rounded-lg text-muted-foreground hover:bg-foreground/5" aria-label={m.kb_open()} title="{m.kb_open()} (?)" onclick={onhelp} data-testid="shortcuts-open"><KeyboardIcon class="size-5" /></button>
		<AccountMenu {slug} />
	</div>
</nav>
