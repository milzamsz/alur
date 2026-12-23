<script lang="ts">
	import XIcon from '@lucide/svelte/icons/x';
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { session } from '#lib/session.svelte';
	import { ai, loadAi } from '#lib/ai.svelte';
	import { toast } from 'svelte-sonner';
	import type { components } from '#lib/api/schema';
	import MemoryPanel from '#lib/ai/memory-panel.svelte';
	import AgentsPanel from '#lib/ai/agents-panel.svelte';

	const slug = $derived(page.params.ws ?? '');
	const memoryOnly = $derived(page.url.searchParams.get('section') === 'memory');
	const me = $derived(session.workspaces.find((w) => w.slug === slug));
	const canManage = $derived(me?.role === 'owner' || me?.role === 'admin');
	let error = $state('');
	let providers = $state<components['schemas']['AiProvider'][]>([]);
	let serverModel = $state(false);
	let kind = $state<'openai_compatible' | 'anthropic'>('openai_compatible');
	let pName = $state('');
	let pBase = $state('');
	let pModel = $state('');
	let pKey = $state('');
	let pDefault = $state(false);
	$effect(() => loadAi(slug));
	// What the workspace lets the assistant do. A change is saved as soon as it is made.
	let set = $state({ enabled: true, agents_enabled: true, memory_enabled: true });
	$effect(() => {
		if (!canManage) return;
		ok(client.GET('/api/v2/workspaces/{ws}/ai/settings', { params: { path: { ws: slug } } })).then((r) => (set = r)).catch(() => undefined);
	});
	async function saveSettings(next: typeof set) {
		try {
			set = await ok(client.PUT('/api/v2/workspaces/{ws}/ai/settings', { params: { path: { ws: slug } }, body: next }));
			toast.success(m.ais_saved());
			loadAi(slug, true);
		} catch (err) {
			toast.error(errorText(err, m.ais_error()));
		}
	}

	async function loadProviders() {
		try {
			const r = await ok(client.GET('/api/v2/workspaces/{ws}/ai/providers', { params: { path: { ws: slug } } }));
			providers = r.items;
			serverModel = r.server_model;
		} catch {
			providers = [];
		}
	}
	$effect(() => {
		if (canManage && !memoryOnly) loadProviders();
	});
	async function addProvider(e: Event) {
		e.preventDefault();
		error = '';
		try {
			await ok(client.POST('/api/v2/workspaces/{ws}/ai/providers', { params: { path: { ws: slug } }, body: { kind, name: pName, model: pModel, ...(kind === 'openai_compatible' ? { base_url: pBase } : {}), ...(pKey ? { api_key: pKey } : {}), default: pDefault } }));
			pName = pBase = pModel = pKey = '';
			pDefault = false;
			toast.success(m.mdl_added());
			await loadProviders();
			ai.ready = false;
			loadAi(slug, true);
		} catch (err) {
			error = errorText(err, m.as_error());
		}
	}
	async function makeDefault(id: string) {
		try {
			await ok(client.PUT('/api/v2/workspaces/{ws}/ai/providers/{id}/default', { params: { path: { ws: slug, id } } }));
			await loadProviders();
		} catch (err) {
			toast.error(errorText(err, m.as_error()));
		}
	}
	async function removeProvider(id: string) {
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/ai/providers/{id}', { params: { path: { ws: slug, id } } }));
			toast.success(m.mdl_removed());
			await loadProviders();
			loadAi(slug, true);
		} catch (err) {
			toast.error(errorText(err, m.as_error()));
		}
	}

</script>

<svelte:head><title>{memoryOnly ? m.as_memories() : m.as_title()}</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-2xl space-y-6 px-6 py-8">
		<div>
			<h1 class="text-2xl font-semibold">{memoryOnly ? m.as_memories() : m.as_title()}</h1>
			<p class="mt-1 text-xs text-muted-foreground">{canManage ? (ai.enabled ? (memoryOnly ? m.ais_memory_hint() : m.as_hint()) : m.as_off()) : m.mdl_admin_only()}</p>
		</div>
		{#if canManage}
			<section class="space-y-2 text-sm" data-testid="ai-switches" aria-label={m.ais_general()}>
				{#if !memoryOnly}
				<label class="flex items-center gap-3 rounded-lg border px-4 py-3"><span class="min-w-0 flex-1"><span class="block font-medium">{m.ais_ai()}</span><span class="block text-xs text-muted-foreground">{m.ais_ai_hint()}</span></span><input type="checkbox" role="switch" class="size-4" checked={set.enabled} onchange={(e) => saveSettings({ ...set, enabled: e.currentTarget.checked })} /></label>
				<label class="flex items-center gap-3 rounded-lg border px-4 py-3"><span class="min-w-0 flex-1"><span class="block font-medium">{m.ais_agents()}</span><span class="block text-xs text-muted-foreground">{m.ais_agents_hint()}</span></span><input type="checkbox" role="switch" class="size-4" checked={set.agents_enabled} onchange={(e) => saveSettings({ ...set, agents_enabled: e.currentTarget.checked })} /></label>
				{/if}
				<label class="flex items-center gap-3 rounded-lg border px-4 py-3"><span class="min-w-0 flex-1"><span class="block font-medium">{m.ais_memory()}</span><span class="block text-xs text-muted-foreground">{m.ais_memory_hint()}</span></span><input type="checkbox" role="switch" class="size-4" checked={set.memory_enabled} onchange={(e) => saveSettings({ ...set, memory_enabled: e.currentTarget.checked })} /></label>
			</section>
			{#if !memoryOnly}
			<section class="space-y-3 text-sm" data-testid="models">
				<div><h2 class="font-medium">{m.mdl_title()}</h2><p class="mt-1 text-xs text-muted-foreground">{m.mdl_hint()}</p></div>
				<form class="space-y-2" onsubmit={addProvider} aria-label={m.mdl_add()}>
					<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.mdl_kind()}</span>
						<select class="h-9 rounded-md border bg-background px-2" bind:value={kind}>
							<option value="openai_compatible">{m.mdl_kind_openai()}</option>
							<option value="anthropic">{m.mdl_kind_anthropic()}</option>
						</select>
						{#if kind === 'openai_compatible'}<span class="text-xs text-muted-foreground">{m.mdl_kind_help_openai()}</span>{/if}
					</label>
					<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.mdl_name()}</span><input class="h-9 rounded-md border bg-background px-3" bind:value={pName} maxlength="60" placeholder={m.mdl_name_placeholder()} /></label>
					{#if kind === 'openai_compatible'}<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.mdl_base()}</span><input class="h-9 rounded-md border bg-background px-3" bind:value={pBase} maxlength="300" placeholder={m.mdl_base_placeholder()} inputmode="url" /></label>{/if}
					<label class="flex flex-col gap-1"><span class="text-muted-foreground">{m.mdl_model()}</span><input class="h-9 rounded-md border bg-background px-3" bind:value={pModel} maxlength="120" placeholder={m.mdl_model_placeholder()} /></label>
					<label class="flex flex-col gap-1"><span class="text-muted-foreground">{kind === 'openai_compatible' ? m.mdl_key_optional() : m.mdl_key()}</span><input class="h-9 rounded-md border bg-background px-3" type="password" autocomplete="off" bind:value={pKey} maxlength="500" /></label>
					{#if providers.length}<label class="flex items-center gap-2"><input type="checkbox" bind:checked={pDefault} /> {m.mdl_default_check()}</label>{/if}
					<button class="h-9 rounded-md border px-3 hover:bg-foreground/[.04]">{m.mdl_add()}</button>
				</form>
				{#if providers.length === 0}<p class="text-muted-foreground">{serverModel ? m.mdl_server() : m.mdl_none()}</p>{:else}
					<ul class="divide-y rounded-lg border">
						{#each providers as p (p.id)}
							<li class="flex items-center gap-3 px-3 py-2">
								<span class="min-w-0 flex-1"><span class="block font-medium">{p.name} {#if p.default}<span class="ml-1 rounded border px-1.5 py-0.5 text-[11px] font-normal text-foreground">{m.mdl_default()}</span>{/if}</span>
									<span class="block truncate text-xs text-muted-foreground">{p.kind === 'anthropic' ? m.mdl_kind_anthropic() : m.mdl_kind_openai()} · {p.model}{p.base_url ? ' · ' + p.base_url : ''} · {p.key_set ? m.mdl_key_hint({ hint: p.key_hint }) : m.mdl_no_key()}</span></span>
								{#if !p.default}<button class="text-xs hover:underline" onclick={() => makeDefault(p.id)}>{m.mdl_make_default()}</button>{/if}
								<button class="text-xs text-destructive hover:underline" aria-label={m.mdl_remove({ name: p.name })} onclick={() => removeProvider(p.id)}><XIcon class="size-3.5" aria-hidden="true" /></button>
							</li>
						{/each}
					</ul>
				{/if}
			</section>
			{/if}
		{/if}
		{#if canManage && ai.enabled}
			<MemoryPanel {slug} />
			{#if !memoryOnly}<AgentsPanel {slug} />{/if}
			{#if error}<p role="alert" class="text-sm text-destructive">{error}</p>{/if}
		{/if}
	</div>
</div>
