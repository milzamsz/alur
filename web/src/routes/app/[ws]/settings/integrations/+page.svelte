<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { session } from '#lib/session.svelte';
	import { toast } from 'svelte-sonner';
	import type { components } from '#lib/api/schema';

	type Settings = components['schemas']['GithubSettings'];
	const slug = $derived(page.params.ws ?? '');
	const me = $derived(session.workspaces.find((w) => w.slug === slug));
	const canManage = $derived(me?.role === 'owner' || me?.role === 'admin');
	let github = $state<Settings | null>(null);
	let secret = $state('');

	$effect(() => {
		void slug;
		if (!canManage) return;
		ok(client.GET('/api/v2/workspaces/{ws}/integrations/github', { params: { path: { ws: slug } } }))
			.then((r) => (github = r))
			.catch(() => (github = null));
	});
	async function set(enabled: boolean, rotate = false) {
		try {
			const r = await ok(client.PUT('/api/v2/workspaces/{ws}/integrations/github', { params: { path: { ws: slug } }, body: { enabled, rotate } }));
			github = r;
			if (r.secret) secret = r.secret;
		} catch (err) {
			toast.error(errorText(err, m.gh_error()));
		}
	}
	const address = $derived(github?.webhook_path ? `${location.origin}${github.webhook_path}` : '');
</script>

<svelte:head><title>{m.set_integrations()}</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-2xl space-y-6 px-6 py-8">
		<h1 class="text-sm font-medium">{m.set_integrations()}</h1>
		{#if !canManage}
			<p class="text-xs text-muted-foreground">{m.int_admin_only()}</p>
		{:else}
			<section class="space-y-3 rounded-lg border p-4 text-sm" data-testid="github">
				<h2 class="font-medium">{m.gh_title()}</h2>
				<p class="text-xs text-muted-foreground">{m.gh_hint()}</p>
				<label class="flex items-center gap-2"><input type="checkbox" role="switch" checked={github?.enabled ?? false} onchange={(e) => set(e.currentTarget.checked)} />{m.gh_on()}</label>
				{#if github?.enabled && address}
					<div><p class="text-muted-foreground">{m.gh_address()}</p><code class="block break-all rounded bg-muted px-2 py-1 text-xs" data-testid="gh-address">{address}</code></div>
					{#if secret}<div role="status" class="rounded border border-primary/40 bg-primary/5 p-2"><p class="font-medium">{m.gh_secret_title()}</p><code class="block break-all text-xs" data-testid="gh-secret">{secret}</code></div>{/if}
					<p class="text-xs text-muted-foreground">{m.gh_steps()}</p>
					<button class="text-muted-foreground hover:underline" onclick={() => set(true, true)}>{m.gh_rotate()}</button> <span class="text-xs text-muted-foreground">{m.gh_rotate_hint()}</span>
				{/if}
			</section>
			<section class="space-y-2 rounded-lg border p-4 text-sm">
				<h2 class="font-medium">{m.gh_slack_title()}</h2>
				<p class="text-xs text-muted-foreground">{m.gh_slack_hint()}</p>
				<a class="underline-offset-2 hover:underline" href="/app/{slug}/settings/webhooks">{m.gh_slack_link()}</a>
			</section>
		{/if}
	</div>
</div>
