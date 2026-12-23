<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import * as Dialog from '#lib/components/ui/dialog';
	import { shortcuts, type Group } from './map';
	import { show } from './match';

	let { open = $bindable(false) }: { open: boolean } = $props();
	const mac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform);
	// The words of each shortcut, by its id.
	const words: Record<string, () => string> = {
		palette: m.kb_palette, help: m.kb_help, sidebar: m.kb_sidebar, assistant: m.kb_assistant, close: m.kb_close, create: m.kb_create,
		'go-home': m.kb_go_home, 'go-inbox': m.kb_go_inbox, 'go-drafts': m.kb_go_drafts, 'go-work': m.kb_go_work, 'go-projects': m.kb_go_projects,
		'go-views': m.kb_go_views, 'go-cycles': m.kb_go_cycles, 'go-analytics': m.kb_go_analytics, 'go-wiki': m.kb_go_wiki, 'go-stickies': m.kb_go_stickies,
		'go-ask': m.kb_go_ask, 'go-settings': m.kb_go_settings, 'next-row': m.kb_next_row, 'prev-row': m.kb_prev_row, 'open-row': m.kb_open_row, 'pick-row': m.kb_pick_row, slash: m.kb_slash, bold: m.kb_bold, italic: m.kb_italic
	};
	const text = (id: string) => words[id]?.() ?? id;
	const groups: { id: Group; title: () => string }[] = [
		{ id: 'general', title: () => m.kb_g_general() },
		{ id: 'create', title: () => m.kb_g_create() },
		{ id: 'go', title: () => m.kb_g_go() },
		{ id: 'list', title: () => m.kb_g_list() },
		{ id: 'editor', title: () => m.kb_g_editor() }
	];
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="max-h-[85vh] w-[min(94vw,44rem)] overflow-y-auto sm:max-w-none" data-testid="shortcuts-help">
		<Dialog.Title>{m.kb_title()}</Dialog.Title>
		<Dialog.Description class="text-sm text-muted-foreground">{m.kb_hint()}</Dialog.Description>
		<div class="grid gap-6 sm:grid-cols-2">
			{#each groups as g (g.id)}
				<section>
					<h3 class="mb-2 text-xs font-medium uppercase tracking-wide text-muted-foreground">{g.title()}</h3>
					<ul class="space-y-1.5 text-sm">
						{#each shortcuts.filter((s) => s.group === g.id) as s (s.id)}
							<li class="flex items-center gap-3">
								<span class="min-w-0 flex-1">{text(s.id)}</span>
								<span class="flex shrink-0 items-center gap-1">
									{#each show(s.keys, mac) as k, i (i)}{#if i > 0}<span class="text-xs text-muted-foreground">{m.kb_then()}</span>{/if}<kbd class="rounded border bg-muted px-1.5 py-0.5 font-mono text-xs">{k}</kbd>{/each}
								</span>
							</li>
						{/each}
					</ul>
				</section>
			{/each}
		</div>
	</Dialog.Content>
</Dialog.Root>
