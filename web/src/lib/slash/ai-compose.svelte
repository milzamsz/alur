<script lang="ts">
	import SparklesIcon from '@lucide/svelte/icons/sparkles';
	import InfoIcon from '@lucide/svelte/icons/info';
	import ChevronDownIcon from '@lucide/svelte/icons/chevron-down';
	import CheckIcon from '@lucide/svelte/icons/check';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu';
	import { Button } from '#lib/components/ui/button';
	import { m } from '#lib/paraglide/messages.js';
	import { client, ApiError, ok } from '#lib/api';

	// "Ask AI anything": a panel inside a form or a page that asks the assistant for text and hands it to onwrite. It
	// changes nothing itself; the caller decides where the text goes. Without a page the server writes from the prompt alone.
	let { slug, page, onwrite, oncancel, tone: withTone = true }: { slug: string; page?: string; onwrite: (text: string) => void; oncancel: () => void; tone?: boolean } = $props();

	const tones = $derived([
		{ id: 'neutral', label: m.ai_tone_neutral() },
		{ id: 'professional', label: m.ai_tone_professional() },
		{ id: 'casual', label: m.ai_tone_casual() },
		{ id: 'friendly', label: m.ai_tone_friendly() },
		{ id: 'confident', label: m.ai_tone_confident() },
		{ id: 'concise', label: m.ai_tone_concise() }
	]);
	let prompt = $state('');
	let tone = $state<'neutral' | 'professional' | 'casual' | 'friendly' | 'confident' | 'concise'>('neutral');
	let busy = $state(false);
	let error = $state('');
	let box: HTMLTextAreaElement | undefined = $state();
	$effect(() => box?.focus());
	const toneLabel = $derived(tones.find((t) => t.id === tone)?.label ?? '');
	const ready = $derived(prompt.trim().length >= 3 && !busy);

	async function go(e?: Event) {
		e?.preventDefault();
		e?.stopPropagation();
		if (!ready) return;
		busy = true;
		error = '';
		try {
			const r = await ok(client.POST('/api/v2/workspaces/{ws}/ai/write', { params: { path: { ws: slug } }, body: { prompt: prompt.trim(), tone, ...(page ? { page_id: page } : {}) } }));
			onwrite(r.text);
		} catch (err) {
			error = err instanceof ApiError && err.status === 404 ? m.aw_off() : m.aw_error();
		} finally {
			busy = false;
		}
	}
</script>

<div class="space-y-2 rounded-lg border bg-background p-3 text-sm shadow-xs" role="group" aria-label={m.ai_compose_button()} data-testid="ai-compose">
	<textarea
		bind:this={box}
		bind:value={prompt}
		rows="3"
		maxlength="500"
		aria-label={m.aw_prompt()}
		placeholder={m.ai_compose_placeholder()}
		class="w-full resize-none rounded-md border bg-transparent p-2.5 outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50"
		onkeydown={(e) => {
			if (e.key === 'Escape') {
				e.preventDefault();
				e.stopPropagation();
				oncancel();
			} else if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
				e.preventDefault();
				e.stopPropagation();
				void go();
			}
		}}
	></textarea>
	<p class="flex items-start gap-1.5 text-xs text-muted-foreground"><InfoIcon class="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />{m.ai_compose_consent()}</p>
	{#if error}<p role="alert" class="text-xs text-destructive">{error}</p>{/if}
	<div class="flex items-center justify-end gap-2">
		{#if withTone}
			<DropdownMenu.Root>
				<DropdownMenu.Trigger class="mr-auto flex h-8 items-center gap-1 rounded-md bg-muted px-2 text-xs hover:bg-accent" aria-label={m.ai_compose_tone()} title={m.ai_compose_tone()}>
					{toneLabel}<ChevronDownIcon class="size-3.5" aria-hidden="true" />
				</DropdownMenu.Trigger>
				<DropdownMenu.Content align="start" class="w-40">
					{#each tones as t (t.id)}
						<DropdownMenu.Item onSelect={() => (tone = t.id as typeof tone)}>{t.label}{#if tone === t.id}<CheckIcon class="ml-auto size-3.5" aria-hidden="true" />{/if}</DropdownMenu.Item>
					{/each}
				</DropdownMenu.Content>
			</DropdownMenu.Root>
		{/if}
		<Button type="button" variant="ghost" size="sm" onclick={oncancel}>{m.ai_compose_discard()}</Button>
		<Button type="button" size="sm" disabled={!ready} aria-busy={busy} onclick={() => go()}><SparklesIcon class="size-3.5" aria-hidden="true" />{busy ? m.ai_compose_generating() : m.ai_compose_generate()}</Button>
	</div>
</div>
