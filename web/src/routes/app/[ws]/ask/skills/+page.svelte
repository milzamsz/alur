<script lang="ts">
	import XIcon from '@lucide/svelte/icons/x';
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { client, ApiError, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { session } from '#lib/session.svelte';
	import { toast } from 'svelte-sonner';
	import type { components } from '#lib/api/schema';

	type Skill = components['schemas']['AiSkill'];
	const slug = $derived(page.params.ws ?? '');
	const staff = $derived(['owner', 'admin'].includes(session.workspaces.find((w) => w.slug === slug)?.role ?? ''));
	let tab = $state<'workspace' | 'personal'>('workspace');
	let custom = $state<Skill[]>([]);
	let adding = $state(false);
	let name = $state('');
	let description = $state('');
	let prompt = $state('');
	let error = $state('');

	// Ready-made questions: asking one opens the chat with the question already sent.
	const system = $derived([
		{ name: '/my-work', desc: m.aiw_sk_my_work_d(), q: m.aiw_sk_my_work_q() },
		{ name: '/standup', desc: m.aiw_sk_standup_d(), q: m.aiw_sk_standup_q() },
		{ name: '/project-status', desc: m.aiw_sk_status_d(), q: m.aiw_sk_status_q() },
		{ name: '/blocked-items', desc: m.aiw_sk_blocked_d(), q: m.aiw_sk_blocked_q() },
		{ name: '/needs-attention', desc: m.aiw_sk_attention_d(), q: m.aiw_sk_attention_q() },
		{ name: '/recent-activity', desc: m.aiw_sk_recent_d(), q: m.aiw_sk_recent_q() }
	]);
	const shown = $derived(custom.filter((k) => k.scope === tab));
	const canAdd = $derived(tab === 'personal' || staff);

	async function load() {
		try {
			custom = (await ok(client.GET('/api/v2/workspaces/{ws}/ai/skills', { params: { path: { ws: slug } } }))).items;
		} catch {
			custom = [];
		}
	}
	$effect(() => {
		slug;
		load();
	});
	async function add(e: Event) {
		e.preventDefault();
		error = '';
		try {
			await ok(client.POST('/api/v2/workspaces/{ws}/ai/skills', { params: { path: { ws: slug } }, body: { scope: tab, name, description, prompt } }));
			name = description = prompt = '';
			adding = false;
			await load();
		} catch (err) {
			error = err instanceof ApiError && err.status === 409 ? m.sk_taken() : errorText(err, m.sk_error());
		}
	}
	async function remove(k: Skill) {
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/ai/skills/{id}', { params: { path: { ws: slug, id: k.id } } }));
			await load();
		} catch (err) {
			toast.error(errorText(err, m.sk_error()));
		}
	}
	const ask = (q: string) => `/app/${slug}/ask?q=${encodeURIComponent(q)}`;
	const tabClass = (on: boolean) => 'border-b-2 px-3 py-2 text-sm ' + (on ? 'border-foreground font-medium' : 'border-transparent text-muted-foreground');
	const field = 'w-full rounded-md border bg-background px-3 text-sm';
</script>

<svelte:head><title>{m.aiw_skills()}</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-2xl space-y-4 p-6">
		<div>
			<h1 class="text-lg font-semibold">{m.aiw_skills()}</h1>
			<p class="mt-1 text-sm text-muted-foreground">{m.sk_hint_custom()}</p>
		</div>
		<div class="flex items-center gap-1 border-b" role="tablist">
			<button role="tab" aria-selected={tab === 'workspace'} class={tabClass(tab === 'workspace')} onclick={() => ((tab = 'workspace'), (adding = false))}>{m.sk_workspace()}</button>
			<button role="tab" aria-selected={tab === 'personal'} class={tabClass(tab === 'personal')} onclick={() => ((tab = 'personal'), (adding = false))}>{m.sk_personal()}</button>
			{#if canAdd}<button class="mb-1 ml-auto h-9 rounded-md bg-primary px-3 text-sm font-medium text-primary-foreground" onclick={() => (adding = !adding)} data-testid="skill-add">{tab === 'workspace' ? m.sk_add_workspace() : m.sk_add_personal()}</button>{/if}
		</div>
		{#if adding}
			<form class="space-y-3 rounded-lg border p-4 text-sm" onsubmit={add} aria-label={tab === 'workspace' ? m.sk_add_workspace() : m.sk_add_personal()}>
				<label class="flex flex-col gap-1"><span class="font-medium">{m.sk_name()}</span><span class="text-xs text-muted-foreground">{m.sk_name_hint()}</span><input class="{field} h-9" bind:value={name} maxlength="31" required /></label>
				<label class="flex flex-col gap-1"><span class="font-medium">{m.sk_description()}</span><input class="{field} h-9" bind:value={description} maxlength="200" /></label>
				<label class="flex flex-col gap-1"><span class="font-medium">{m.sk_prompt()}</span><span class="text-xs text-muted-foreground">{m.sk_prompt_hint()}</span><textarea class="{field} min-h-24 py-2" bind:value={prompt} maxlength="500" required></textarea></label>
				{#if error}<p role="alert" class="text-destructive">{error}</p>{/if}
				<div class="flex justify-end gap-2"><button type="button" class="h-9 rounded-md px-3 hover:bg-foreground/5" onclick={() => (adding = false)}>{m.sk_cancel()}</button><button class="h-9 rounded-md bg-primary px-3 text-primary-foreground">{m.sk_save()}</button></div>
			</form>
		{/if}
		<ul class="space-y-2" data-testid="skills">
			{#if tab === 'workspace'}
				{#each system as s (s.name)}
					<li>
						<a class="flex items-center gap-3 rounded-lg border px-4 py-3 hover:bg-foreground/[.03]" href={ask(s.q)} aria-label={m.aiw_skill_ask({ name: s.name })}>
							<span class="min-w-0 flex-1"><span class="block text-sm font-medium">{s.name}</span><span class="block text-xs text-muted-foreground">{s.desc}</span></span>
							<span class="rounded border px-2 py-0.5 text-xs">{m.aiw_skill_system()}</span>
						</a>
					</li>
				{/each}
			{/if}
			{#each shown as k (k.id)}
				<li class="flex items-center gap-3 rounded-lg border px-4 py-3 hover:bg-foreground/[.03]">
					<a class="min-w-0 flex-1" href={ask(k.prompt)} aria-label={m.aiw_skill_ask({ name: '/' + k.name })}><span class="block text-sm font-medium">/{k.name}</span><span class="block text-xs text-muted-foreground">{k.description || k.prompt}</span></a>
					{#if k.scope === 'personal' || staff}<button class="text-xs text-destructive hover:underline" aria-label={m.sk_delete({ name: '/' + k.name })} onclick={() => remove(k)}><XIcon class="size-3.5" aria-hidden="true" /></button>{/if}
				</li>
			{/each}
			{#if tab === 'personal' && shown.length === 0}
				<li class="rounded-lg border p-8 text-center"><p class="text-sm font-medium">{m.sk_none()}</p><p class="mt-1 text-sm text-muted-foreground">{m.sk_none_hint()}</p></li>
			{/if}
		</ul>
	</div>
</div>
