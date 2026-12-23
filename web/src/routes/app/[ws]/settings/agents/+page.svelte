<script lang="ts">
	import { confirmDialog } from '#lib/confirm.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { errorText } from '#lib/errors';
	import { client, ok } from '#lib/api';
	import { Button } from '#lib/components/ui/button';
	import { Input } from '#lib/components/ui/input';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';

	type Token = { id: string; name: string; scope: 'read' | 'write'; workspace: string; expires_at: string | null; last_used_at: string | null };
	const slug = $derived(page.params.ws ?? '');
	const mcpUrl = $derived(`${page.url.origin}/mcp`);
	let tokens = $state<Token[]>([]);
	let name = $state('');
	let scope = $state<'read' | 'write'>('write');
	let nameError = $state('');
	let fresh = $state('');
	let busy = $state(false);

	const mine = $derived(tokens.filter((t) => t.workspace === slug));
	const day = (iso: string) => new Date(iso).toLocaleDateString(getLocale(), { dateStyle: 'medium' });

	async function load() {
		try {
			tokens = (await ok(client.GET('/api/v2/tokens'))).items as Token[];
		} catch (e) {
			toast.error(errorText(e, m.set_token_error_load()));
		}
	}
	onMount(load);

	async function create(e: Event) {
		e.preventDefault();
		if (!name.trim()) {
			nameError = m.set_token_name_required();
			return;
		}
		nameError = '';
		busy = true;
		try {
			const made = await ok(client.POST('/api/v2/tokens', { body: { name: name.trim(), workspace: slug, scope } }));
			fresh = made.token;
			name = '';
			await load();
		} catch (err) {
			toast.error(errorText(err, m.set_token_error()));
		} finally {
			busy = false;
		}
	}
	async function revoke(t: Token) {
		if (!(await confirmDialog({ title: m.set_token_confirm({ name: t.name }), action: m.confirm_ok() }))) return;
		try {
			await ok(client.DELETE('/api/v2/tokens/{id}', { params: { path: { id: t.id } } }));
			toast.success(m.set_token_revoked());
			await load();
		} catch (err) {
			toast.error(errorText(err, m.set_token_error_revoke()));
		}
	}
	async function copy(text: string) {
		try {
			await navigator.clipboard.writeText(text);
			toast.success(m.set_agents_copied());
		} catch {
			/* the text stays selectable on the page */
		}
	}
	const command = $derived(`claude mcp add --transport http alur ${mcpUrl} --header "Authorization: Bearer <token>"`);
</script>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-3xl space-y-10 px-6 py-8">
		<section class="space-y-3">
			<h1 class="text-sm font-medium">{m.set_agents_title()}</h1>
			<p class="text-sm text-muted-foreground">{m.set_agents_intro()}</p>
			<div>
				<div class="mb-1 text-xs text-muted-foreground">{m.set_agents_url()}</div>
				<div class="flex items-center gap-2">
					<code class="min-w-0 flex-1 truncate rounded-md border bg-muted/40 px-3 py-2 text-sm" data-testid="mcp-url">{mcpUrl}</code>
					<Button variant="outline" onclick={() => copy(mcpUrl)}>{m.set_agents_copy()}</Button>
				</div>
			</div>
			<div>
				<div class="mb-1 text-xs text-muted-foreground">{m.set_agents_command()}</div>
				<div class="flex items-start gap-2">
					<code class="min-w-0 flex-1 break-all rounded-md border bg-muted/40 px-3 py-2 text-xs">{command}</code>
					<Button variant="outline" onclick={() => copy(command)}>{m.set_agents_copy()}</Button>
				</div>
			</div>
		</section>

		<section class="space-y-3">
			<div>
				<h2 class="text-sm font-medium">{m.set_tokens_title()}</h2>
				<p class="mt-1 text-xs text-muted-foreground">{m.set_tokens_hint()}</p>
			</div>
			<form class="flex flex-wrap items-start gap-2" onsubmit={create} novalidate>
				<div>
					<Input class="w-60" aria-label={m.set_token_name()} placeholder={m.set_token_name()} aria-invalid={nameError ? 'true' : undefined} bind:value={name} />
					{#if nameError}<p class="mt-1 text-xs text-destructive" role="alert">{nameError}</p>{/if}
				</div>
				<select class="h-9 rounded-md border bg-background px-2 text-sm" aria-label={m.set_token_access()} bind:value={scope}>
					<option value="write">{m.set_token_write()}</option>
					<option value="read">{m.set_token_read()}</option>
				</select>
				<Button type="submit" disabled={busy} aria-busy={busy}>{m.set_token_create()}</Button>
			</form>
			{#if fresh}
				<div class="rounded-md border border-green-300 bg-green-50 p-3 text-sm dark:border-green-800 dark:bg-green-950" role="status" data-testid="new-token">
					<p class="mb-2 text-xs text-green-900 dark:text-green-200">{m.set_token_new()}</p>
					<div class="flex items-center gap-2">
						<code class="min-w-0 flex-1 break-all text-xs">{fresh}</code>
						<Button variant="outline" onclick={() => copy(fresh)}>{m.set_agents_copy()}</Button>
					</div>
				</div>
			{/if}
			<ul class="divide-y rounded-lg border" data-testid="tokens">
				{#each mine as t (t.id)}
					<li class="flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-2.5 text-sm">
						<span class="font-medium">{t.name}</span>
						<span class="rounded bg-muted px-1.5 py-0.5 text-xs">{t.scope === 'write' ? m.set_token_write() : m.set_token_read()}</span>
						<span class="text-xs text-muted-foreground">{t.expires_at ? m.set_token_expires({ date: day(t.expires_at) }) : m.set_token_never()}</span>
						<span class="text-xs text-muted-foreground">{t.last_used_at ? m.set_token_used({ date: day(t.last_used_at) }) : m.set_token_unused()}</span>
						<button class="ml-auto text-xs text-muted-foreground hover:text-destructive" aria-label={m.set_token_revoke_name({ name: t.name })} onclick={() => revoke(t)}>{m.set_token_revoke()}</button>
					</li>
				{:else}
					<li class="px-4 py-6 text-center text-sm text-muted-foreground">{m.set_tokens_none()}</li>
				{/each}
			</ul>
		</section>
	</div>
</div>

<svelte:head>
	<title>{m.set_agents()}</title>
</svelte:head>
