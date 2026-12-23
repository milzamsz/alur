<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { goto } from '$app/navigation';
	import { client, ApiError, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { toast } from 'svelte-sonner';
	import { untrack } from 'svelte';
	import XIcon from '@lucide/svelte/icons/x';
	import type { components } from '#lib/api/schema';

	type Agent = components['schemas']['AiAgent'];
	type Trigger = components['schemas']['AiTrigger'];
	// The form of an agent: what it is called, what it does, and what sets it in motion. It makes a new agent, or changes
	// the one it is given.
	let { slug, agent = null, start }: { slug: string; agent?: Agent | null; start?: { name: string; description: string; instructions: string; triggers: Trigger[] } } = $props();

	// what the form starts with is read once: the page keys the form, so another agent is another form
	const first = untrack(() => agent ?? start ?? { name: '', description: '', instructions: '', triggers: [] });
	let name = $state(first.name);
	let description = $state(first.description);
	let instructions = $state(first.instructions);
	let triggers = $state<Trigger[]>(first.triggers.map((t) => ({ ...t })));
	let pick = $state('mention');
	let busy = $state(false);
	let error = $state('');

	const label = (t: Trigger) => (t.kind === 'mention' ? m.ag_t_mention() : t.kind === 'item_created' ? m.ag_t_item_created() : t.every === 'weekly' ? m.ag_t_weekly() : m.ag_t_daily());
	// The triggers read as one sentence, so the whole of when the agent runs is seen at once.
	const sentence = $derived.by(() => {
		const parts = triggers.map((t) => label(t).charAt(0).toLowerCase() + label(t).slice(1));
		const when = parts.length > 1 ? parts.slice(0, -1).join(', ') + ' ' + m.ag_and() + ' ' + parts[parts.length - 1] : (parts[0] ?? '');
		return when ? m.ag_runs_when({ when }) : '';
	});
	const picked = $derived<Trigger>(pick === 'daily' || pick === 'weekly' ? { kind: 'schedule', every: pick } : { kind: pick as 'mention' | 'item_created' });
	const already = $derived(triggers.some((t) => t.kind === picked.kind && (t.kind !== 'schedule' || t.every === (picked as { every?: string }).every)));
	function add() {
		const t: Trigger = pick === 'daily' || pick === 'weekly' ? { kind: 'schedule', every: pick } : { kind: pick as 'mention' | 'item_created' };
		// one of each kind: choosing a schedule again replaces the one there
		triggers = [...triggers.filter((x) => x.kind !== t.kind), t].slice(0, 3);
	}
	const slugOf = (n: string) => n.trim().toLowerCase().split(/\s+/).join('-');

	async function save(e: Event) {
		e.preventDefault();
		if (busy) return;
		busy = true;
		error = '';
		const body = { name, description, instructions, triggers };
		try {
			if (agent) await ok(client.PUT('/api/v2/workspaces/{ws}/ai/agents/{id}', { params: { path: { ws: slug, id: agent.id } }, body }));
			else await ok(client.POST('/api/v2/workspaces/{ws}/ai/agents', { params: { path: { ws: slug } }, body }));
			toast.success(m.ag_saved());
			goto(`/app/${slug}/ask/agents`);
		} catch (err) {
			error = err instanceof ApiError && err.status === 409 ? m.ag_name_taken() : errorText(err, m.ag_error());
		} finally {
			busy = false;
		}
	}
	const field = 'w-full rounded-md border bg-background px-3 text-sm';
</script>

<form class="space-y-5" onsubmit={save} aria-label={agent ? m.ag_form_edit() : m.ag_form_new()} data-testid="agent-form">
	<label class="flex flex-col gap-1.5 text-sm"><span class="font-medium">{m.ag_name()} <span class="text-destructive" aria-hidden="true">*</span></span>
		<input class="{field} h-10" bind:value={name} maxlength="60" placeholder={m.ag_name_placeholder()} required /></label>
	<label class="flex flex-col gap-1.5 text-sm"><span class="font-medium">{m.ag_description()}</span>
		<textarea class="{field} min-h-20 py-2" bind:value={description} maxlength="300" placeholder={m.ag_description_placeholder()}></textarea></label>
	<label class="flex flex-col gap-1.5 text-sm"><span class="font-medium">{m.ag_instructions()} <span class="text-destructive" aria-hidden="true">*</span></span>
		<span class="text-xs text-muted-foreground">{m.ag_instructions_hint()}</span>
		<textarea class="{field} min-h-40 py-2" bind:value={instructions} maxlength="2000" placeholder={m.ag_instructions_placeholder()} required></textarea></label>
	<fieldset class="space-y-2 text-sm" data-testid="agent-triggers">
		<legend class="font-medium">{m.ag_triggers()}</legend>
		<p class="text-xs text-muted-foreground">{m.ag_triggers_hint()}</p>
		{#if triggers.length === 0}<p class="text-muted-foreground">{m.ag_no_triggers()}</p>{:else}<p class="rounded-md bg-muted/50 px-3 py-2" data-testid="agent-sentence">{sentence}</p>{/if}
		<ul class="space-y-1">
			{#each triggers as t (t.kind)}
				<li class="flex items-center gap-2 rounded-md border px-3 py-2">
					<span class="min-w-0 flex-1">{label(t)}{#if t.kind === 'mention' && name.trim()} <span class="text-xs text-muted-foreground">{m.ag_mention_hint({ mention: '@' + slugOf(name) })}</span>{/if}</span>
					<button type="button" class="grid size-6 place-items-center rounded hover:bg-foreground/5" aria-label={m.ag_remove_trigger({ name: label(t) })} onclick={() => (triggers = triggers.filter((x) => x.kind !== t.kind))}><XIcon class="size-3.5" /></button>
				</li>
			{/each}
		</ul>
		<div class="flex gap-2">
			<select class="h-9 min-w-0 flex-1 rounded-md border bg-background px-2" aria-label={m.ag_triggers()} bind:value={pick}>
				<option value="mention">{m.ag_t_mention()}</option>
				<option value="item_created">{m.ag_t_item_created()}</option>
				<option value="daily">{m.ag_t_daily()}</option>
				<option value="weekly">{m.ag_t_weekly()}</option>
			</select>
			<button type="button" class="h-9 rounded-md border px-3 hover:bg-foreground/[.04] disabled:opacity-50" disabled={already || (triggers.length >= 3 && !triggers.some((t) => t.kind === picked.kind))} title={already ? m.ag_already() : undefined} onclick={add}>{m.ag_add_trigger()}</button>
		</div>
	</fieldset>
	{#if error}<p role="alert" class="text-sm text-destructive">{error}</p>{/if}
	<div class="flex justify-end gap-2 border-t pt-4">
		<a class="grid h-9 place-items-center rounded-md px-4 text-sm hover:bg-foreground/5" href="/app/{slug}/ask/agents">{m.ag_cancel()}</a>
		<button class="h-9 rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60" disabled={busy || !name.trim() || !instructions.trim()}>{agent ? m.ag_save() : m.ag_create_button()}</button>
	</div>
</form>
