<!-- Adapted from Edra shadcn Toolbar.svelte at 2b9b02599bb8775a3718defc70364101e656105d. See LICENSE. -->
<script lang="ts">
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu';
	import { isInTable, moveTableColumn, moveTableRow, selectedRect } from '@tiptap/pm/tables';
	import { Button } from '#lib/components/ui/button';
	import { m } from '#lib/paraglide/messages.js';
	import { tick } from 'svelte';
	import type { Editor } from '@tiptap/core';
	import '#lib/editor/commands';
	import BoldIcon from '@lucide/svelte/icons/bold';
	import ItalicIcon from '@lucide/svelte/icons/italic';
	import UnderlineIcon from '@lucide/svelte/icons/underline';
	import StrikeIcon from '@lucide/svelte/icons/strikethrough';
	import ListIcon from '@lucide/svelte/icons/list';
	import OrderedIcon from '@lucide/svelte/icons/list-ordered';
	import TodoIcon from '@lucide/svelte/icons/list-checks';
	import QuoteIcon from '@lucide/svelte/icons/quote';
	import CodeIcon from '@lucide/svelte/icons/code';
	import LinkIcon from '@lucide/svelte/icons/link-2';
	import TableIcon from '@lucide/svelte/icons/table';
	import ImageIcon from '@lucide/svelte/icons/image';
	import MinusIcon from '@lucide/svelte/icons/minus';
	import ChevronIcon from '@lucide/svelte/icons/chevron-down';
	import PaperclipIcon from '@lucide/svelte/icons/paperclip';
	import SparklesIcon from '@lucide/svelte/icons/sparkles';
	import UndoIcon from '@lucide/svelte/icons/undo-2';
	import RedoIcon from '@lucide/svelte/icons/redo-2';

	// The buttons above a page. They change the document with the editor's commands (nothing is typed into the text), and show what
	// the cursor is in: `rev` moves with every change of the document or the selection, so the pressed buttons follow it.
	let { editor, rev, onlink, onpick, onsummary, onundo, onredo, compact = false }: { editor: Editor | undefined; rev: number; onlink: () => void; onpick?: (kind: 'image' | 'file') => void; onsummary?: () => void; onundo?: () => void; onredo?: () => void; compact?: boolean } = $props();
	const on = (name: string, attrs?: Record<string, unknown>) => (void rev, editor?.isActive(name, attrs) ?? false);
	const run = (f: (c: ReturnType<Editor['chain']>) => ReturnType<Editor['chain']>) => editor && f(editor.chain().focus()).run();

	const styles = $derived([
		{ label: m.sl_text(), active: on('paragraph'), act: () => run((c) => c.setParagraph()) },
		{ label: m.sl_h1(), active: on('heading', { level: 1 }), act: () => run((c) => c.setNode('heading', { level: 1 })) },
		{ label: m.sl_h2(), active: on('heading', { level: 2 }), act: () => run((c) => c.setNode('heading', { level: 2 })) },
		{ label: m.sl_h3(), active: on('heading', { level: 3 }), act: () => run((c) => c.setNode('heading', { level: 3 })) },
		{ label: m.sl_quote(), active: on('blockquote'), act: () => run((c) => c.toggleBlockquote()) },
		{ label: m.sl_code(), active: on('codeBlock'), act: () => run((c) => c.toggleCodeBlock()) }
	]);
	const current = $derived(styles.find((s) => s.active)?.label ?? m.tb_style());
	const groups = $derived([
		[
			{ label: m.tb_bold(), icon: BoldIcon, active: on('bold'), act: () => run((c) => c.toggleBold()) },
			{ label: m.tb_italic(), icon: ItalicIcon, active: on('italic'), act: () => run((c) => c.toggleItalic()) },
			{ label: m.tb_underline(), icon: UnderlineIcon, active: on('underline'), act: () => run((c) => c.toggleUnderline()) },
			{ label: m.tb_strike(), icon: StrikeIcon, active: on('strike'), act: () => run((c) => c.toggleStrike()) }
		],
		[
			{ label: m.tb_numbers(), icon: OrderedIcon, active: on('orderedList'), act: () => run((c) => c.toggleOrderedList()) },
			{ label: m.tb_bullets(), icon: ListIcon, active: on('bulletList'), act: () => run((c) => c.toggleBulletList()) },
			{ label: m.tb_todo(), icon: TodoIcon, active: on('taskList'), act: () => run((c) => c.toggleTaskList()) }
		],
		[
			...(compact ? [] : [{ label: m.tb_quote(), icon: QuoteIcon, active: on('blockquote'), act: () => run((c) => c.toggleBlockquote()) }]),
			{ label: m.tb_code(), icon: CodeIcon, active: on('code'), act: () => run((c) => c.toggleCode()) }
		],
		[
			{ label: m.tb_link(), icon: LinkIcon, active: on('link'), act: onlink },
			{ label: m.tb_table(), icon: TableIcon, active: on('table'), act: () => run((c) => c.insertTable({ rows: 3, cols: 3, withHeaderRow: true })) },
			...(onpick ? [{ label: m.tb_image(), icon: ImageIcon, active: false, act: () => onpick?.('image') }] : []),
			...(compact ? [] : [{ label: m.tb_divider(), icon: MinusIcon, active: false, act: () => run((c) => c.setHorizontalRule()) }])
		]
	]);
	const table = $derived((void rev, editor && isInTable(editor.state) ? selectedRect(editor.state) : null));
	function moveTablePart(axis: 'row' | 'column', offset: number, execute = false) {
		if (!editor || !table) return false;
		const from = axis === 'row' ? table.top : table.left;
		const to = from + offset;
		const size = axis === 'row' ? table.map.height : table.map.width;
		if (to < 0 || to >= size) return false;
		const command = (axis === 'row' ? moveTableRow : moveTableColumn)({ from, to });
		if (!execute) return command(editor.state);
		const moved = command(editor.state, editor.view.dispatch);
		if (moved) editor.commands.focus();
		return moved;
	}
	let styleOpen = $state(false);
	let styleAt = $state({ left: 0, top: 0 }); // the menu is fixed to the screen: the toolbar scrolls sideways and would cut it off
	let styleBtn = $state<HTMLButtonElement | null>(null);
	let styleMenu = $state<HTMLUListElement>();
	async function toggleStyles(event: MouseEvent) {
		const rect = styleBtn?.getBoundingClientRect();
		if (rect) styleAt = { left: rect.left, top: rect.bottom + 4 };
		styleOpen = !styleOpen;
		if (styleOpen && event.detail === 0) {
			await tick();
			styleMenu?.querySelector<HTMLElement>('[role=menuitem]')?.focus();
		}
	}
	const btn = 'grid size-7 place-items-center rounded-md hover:bg-accent disabled:opacity-40';
</script>

<svelte:window onmousedown={(e) => { if (styleOpen && !(e.target as HTMLElement).closest?.('[role=toolbar]') && !(e.target as HTMLElement).closest?.('[role=menu]')) styleOpen = false; }} onscroll={() => (styleOpen = false)} />

<div class="relative flex min-w-0 items-center gap-2 border-b px-2 py-1 text-sm" role="toolbar" aria-label={m.tb_label()}>
	<div class="flex min-w-0 flex-1 items-center gap-0.5 overflow-x-auto [scrollbar-width:none] [&>*]:shrink-0">
	<!-- Keep the editor selection on pointer activation while supporting keyboard clicks. -->
	<button type="button" class={btn} aria-label={m.tb_undo()} title={m.tb_undo()} onmousedown={(e) => e.preventDefault()} onclick={onundo}><UndoIcon class="size-4" /></button>
	<button type="button" class={btn} aria-label={m.tb_redo()} title={m.tb_redo()} onmousedown={(e) => e.preventDefault()} onclick={onredo}><RedoIcon class="size-4" /></button>
	<span class="mx-0.5 h-5 w-px bg-border" aria-hidden="true"></span>
	<button type="button" class="flex h-7 items-center gap-1 rounded-md px-2 hover:bg-accent" aria-haspopup="menu" aria-expanded={styleOpen} aria-label={current === m.tb_style() ? current : `${m.tb_style()}: ${current}`} bind:this={styleBtn} onmousedown={(e) => e.preventDefault()} onclick={toggleStyles} onkeydown={(e) => { if (e.key === 'Escape') styleOpen = false; }}>{current}<ChevronIcon class="size-3.5" /></button>
	{#if styleOpen}
		<ul bind:this={styleMenu} role="menu" onkeydown={(event) => {
			if (event.key === 'Escape') {
				event.stopPropagation();
				styleOpen = false;
				styleBtn?.focus();
			}
			if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
				event.preventDefault();
				const options = [...event.currentTarget.querySelectorAll<HTMLElement>('[role=menuitem]')];
				const current = options.indexOf(document.activeElement as HTMLElement);
				options[(current + (event.key === 'ArrowDown' ? 1 : options.length - 1)) % options.length]?.focus();
			}
		}} class="fixed z-50 w-40 rounded-md border bg-popover p-1 shadow-md" style="left:{styleAt.left}px;top:{styleAt.top}px">
			{#each styles as s (s.label)}
				<li role="none"><button type="button" role="menuitem" class="w-full rounded px-2 py-1.5 text-left hover:bg-accent {s.active ? 'bg-accent font-medium' : ''}" onmousedown={(e) => e.preventDefault()} onclick={() => { styleOpen = false; s.act(); }}>{s.label}</button></li>
			{/each}
		</ul>
	{/if}
	{#each groups as g, gi (gi)}
		<span class="mx-0.5 h-5 w-px bg-border" aria-hidden="true"></span>
		{#each g as b (b.label)}
			<Button
				type="button"
				variant="ghost"
				size="icon-xs"
				class={b.active ? 'bg-muted text-foreground' : ''}
				aria-label={b.label}
				aria-pressed={b.active}
				title={b.label}
				onmousedown={(event) => event.preventDefault()}
				onclick={b.act}
			><b.icon class="size-4" /></Button>
		{/each}
	{/each}
	<span class="mx-0.5 h-5 w-px bg-border" aria-hidden="true"></span>
	{#if onpick}<button type="button" class={btn} aria-label={m.tb_attach()} title={m.tb_attach()} onmousedown={(e) => e.preventDefault()} onclick={() => onpick?.('file')}><PaperclipIcon class="size-4" /></button>{/if}
	{#if table}
		<span class="mx-0.5 h-5 w-px bg-border" aria-hidden="true"></span>
		<DropdownMenu.Root>
			<DropdownMenu.Trigger class="flex h-7 items-center gap-1 rounded-md px-2 hover:bg-accent">{m.editor_table_row()} <ChevronIcon class="size-3.5" /></DropdownMenu.Trigger>
			<DropdownMenu.Content align="start" class="min-w-40">
				<DropdownMenu.Item onSelect={() => run((c) => c.addRowBefore())}>{m.editor_table_row_before()}</DropdownMenu.Item>
				<DropdownMenu.Item onSelect={() => run((c) => c.addRowAfter())}>{m.block_add_row()}</DropdownMenu.Item>
				<DropdownMenu.Separator />
				<DropdownMenu.Item disabled={!moveTablePart('row', -1)} onSelect={() => moveTablePart('row', -1, true)}>{m.editor_table_row_up()}</DropdownMenu.Item>
				<DropdownMenu.Item disabled={!moveTablePart('row', 1)} onSelect={() => moveTablePart('row', 1, true)}>{m.editor_table_row_down()}</DropdownMenu.Item>
				<DropdownMenu.Separator />
				<DropdownMenu.Item variant="destructive" onSelect={() => run((c) => c.deleteRow())}>{m.block_del_row()}</DropdownMenu.Item>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
		<DropdownMenu.Root>
			<DropdownMenu.Trigger class="flex h-7 items-center gap-1 rounded-md px-2 hover:bg-accent">{m.editor_table_column()} <ChevronIcon class="size-3.5" /></DropdownMenu.Trigger>
			<DropdownMenu.Content align="start" class="min-w-40">
				<DropdownMenu.Item onSelect={() => run((c) => c.addColumnBefore())}>{m.editor_table_column_before()}</DropdownMenu.Item>
				<DropdownMenu.Item onSelect={() => run((c) => c.addColumnAfter())}>{m.block_add_col()}</DropdownMenu.Item>
				<DropdownMenu.Separator />
				<DropdownMenu.Item disabled={!moveTablePart('column', -1)} onSelect={() => moveTablePart('column', -1, true)}>{m.editor_table_column_left()}</DropdownMenu.Item>
				<DropdownMenu.Item disabled={!moveTablePart('column', 1)} onSelect={() => moveTablePart('column', 1, true)}>{m.editor_table_column_right()}</DropdownMenu.Item>
				<DropdownMenu.Separator />
				<DropdownMenu.Item variant="destructive" onSelect={() => run((c) => c.deleteColumn())}>{m.block_del_col()}</DropdownMenu.Item>
				<DropdownMenu.Item variant="destructive" onSelect={() => run((c) => c.deleteTable())}>{m.block_del_table()}</DropdownMenu.Item>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	{/if}
	</div>
	{#if onsummary}
		<button type="button" class="flex h-7 shrink-0 items-center gap-1.5 rounded-md bg-muted px-2 hover:bg-accent" aria-label={m.ps_button()} title={m.ps_button()} onclick={onsummary} data-testid="ai-summary-button"><SparklesIcon class="size-4" /><span class="hidden sm:inline">{m.ps_button()}</span></button>
	{/if}
</div>
