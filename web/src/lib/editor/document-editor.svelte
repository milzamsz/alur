<script lang="ts">
	import { onDestroy, onMount, untrack } from 'svelte';
	import { Editor, type JSONContent } from '@tiptap/core';
	import { NodeSelection } from '@tiptap/pm/state';
	import StarterKit from '@tiptap/starter-kit';
	import { SlashCommand, type SlashState } from '#lib/slash/tiptap-slash';
	import SlashMenu from '#lib/editor/edra/slash-command.svelte';
	import { commands, filterCommands, type Command } from './commands';
	import { extensions, jsonToMarkdown, legacyToMarkdown, markdownToJSON } from './schema.mjs';
	import { fileView, fileViewPlugin } from './file-view';
	import DropZone from '#lib/files/drop-zone.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { fileKind } from '#lib/files/kind';
	import EditorToolbar from './edra/toolbar.svelte';
	import LinkBox from './link-box.svelte';
	import { typing, suggest, type Person } from '#lib/mentions';
	import './editor.css';

	let { value = '', onchange, disabled = false, label, placeholder = '', oninput, toolbar = false, compact = false, class: className = '', onpick, onsummary, onfiles, files, people = [] }: {
		value?: string;
		onchange?: (text: string) => void;
		disabled?: boolean;
		label: string;
		placeholder?: string;
		oninput?: (text: string) => void;
		toolbar?: boolean;
		compact?: boolean;
		class?: string;
		onpick?: (kind: 'image' | 'file') => void;
		onsummary?: () => void;
		// Files dropped, pasted or chosen: the page uploads them and answers with insertFiles. `files` is the list the links are
		// checked against ("File removed"); undefined while it is not known.
		onfiles?: (files: File[], position?: number) => void;
		files?: readonly { id: string; size: number }[];
		// The people "@" can name (a comment): typing "@" and a few letters lists them, choosing one writes "@address ".
		people?: Person[];
	} = $props();

	let element = $state<HTMLElement>();
	let editor = $state.raw<Editor>();
	let saved = '';
	let loaded = '';
	let rev = $state(0);
	let slash = $state<SlashState | null>(null);
	let slashIndex = $state(0);
	let empty = $state(true);
	let dismissed = '';
	let mentionIndex = $state(0);
	let mentionOff = $state('');
	const mentionId = `mention-${Math.random().toString(36).slice(2, 8)}`;
	// What is being typed as a mention right before the caret, and who it could be.
	const mention = $derived.by(() => {
		void rev;
		if (!editor || disabled || people.length === 0 || !editor.isFocused) return null;
		const { selection } = editor.state;
		if (!selection.empty || selection.$from.parent.type.name !== 'paragraph') return null;
		const before = selection.$from.parent.textBetween(0, selection.$from.parentOffset, undefined, '\uFFFC');
		const t = typing(before, before.length);
		if (!t || mentionOff === `${selection.from}:${t.query}`) return null;
		const options = suggest(people, t.query);
		return options.length ? { options, from: selection.from - (before.length - t.start), to: selection.from } : null;
	});
	$effect(() => {
		void mention?.options.length;
		if (mentionIndex >= (mention?.options.length ?? 0)) mentionIndex = 0;
	});
	function pickPerson(p: Person) {
		if (!mention || !editor) return;
		editor.chain().focus().insertContentAt({ from: mention.from, to: mention.to }, `@${p.email} `).run();
	}
	function mentionKey(e: KeyboardEvent): boolean {
		if (!mention) return false;
		const n = mention.options.length;
		if (e.key === 'ArrowDown' || e.key === 'ArrowUp') mentionIndex = (mentionIndex + (e.key === 'ArrowDown' ? 1 : n - 1)) % n;
		else if (e.key === 'Enter' || e.key === 'Tab') pickPerson(mention.options[mentionIndex]);
		else if (e.key === 'Escape') {
			const t = typing(editor!.state.selection.$from.parent.textBetween(0, editor!.state.selection.$from.parentOffset), editor!.state.selection.$from.parentOffset);
			mentionOff = `${editor!.state.selection.from}:${t?.query ?? ''}`;
			e.stopPropagation(); // closes the list, not the dialog around it
		} else return false;
		return true;
	}

	const asDoc = (text: string) => markdownToJSON(legacyToMarkdown(text));
	const textOf = () => editor?.isEmpty || !editor ? '' : jsonToMarkdown(editor.getJSON());

	const all = commands().filter((c) => c.run || c.upload);
	const slashItems = $derived(slash ? filterCommands(all.filter((command) => !command.upload || pickFile), slash.query) : []);
	$effect(() => {
		void slash?.query;
		slashIndex = 0;
	});
	const slashChange = (v: SlashState | null) => {
		slash = v && `${v.from}:${v.query}` === dismissed ? null : v;
		if (!v) dismissed = '';
	};
	function pick(c: Command) {
		if (!slash || !editor || disabled) return;
		const { from, to } = slash;
		if (c.upload) {
			editor.chain().focus().deleteRange({ from, to }).run();
			pickFile?.(c.upload);
		} else c.run?.(editor, { from, to });
		slash = null;
	}

	let urlBox = $state<{ x: number; y: number; url: string } | null>(null);
	function openLink() {
		if (!editor?.isEditable) return;
		const position = editor.view.coordsAtPos(editor.state.selection.from);
		urlBox = {
			x: Math.max(4, Math.min(position.left, window.innerWidth - 328)),
			y: Math.max(4, Math.min(position.bottom + 6, window.innerHeight - 140)),
			url: String(editor.getAttributes('link').href ?? '')
		};
	}
	function setLink(url: string) {
		urlBox = null;
		if (!editor?.isEditable) return;
		const chain = editor.chain().focus();
		if (!url) chain.extendMarkRange('link').unsetLink().run();
		else if (editor.state.selection.empty && !editor.isActive('link')) chain.insertContent({ type: 'text', text: url, marks: [{ type: 'link', attrs: { href: url } }] }).run();
		else chain.extendMarkRange('link').setLink({ href: url }).run();
	}

	function slashKey(e: KeyboardEvent): boolean {
		if (!slash) return false;
		if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
			const n = Math.max(slashItems.length, 1);
			slashIndex = (slashIndex + (e.key === 'ArrowDown' ? 1 : n - 1)) % n;
			return true;
		}
		if ((e.key === 'Enter' || e.key === 'Tab') && slashItems[slashIndex]) {
			pick(slashItems[slashIndex]);
			return true;
		}
		if (e.key === 'Escape') {
			dismissed = `${slash.from}:${slash.query}`;
			slash = null;
			e.stopPropagation(); // closes the menu, not the dialog around it
			return true;
		}
		return false;
	}


	export function appendMarkdown(markdown: string) {
		if (!editor?.isEditable) return;
		editor.commands.insertContentAt(editor.state.doc.content.size, asDoc(markdown).content ?? []);
	}

	// What the toolbar and the "/" menu do for a file: the page's own picker when it has one, else the editor's.
	let picker = $state<HTMLInputElement>();
	const pickFile = $derived(onpick ?? (onfiles ? (kind: 'image' | 'file') => {
		if (!picker) return;
		picker.accept = kind === 'image' ? 'image/*' : '';
		picker.click();
	} : undefined));

	// A picture is written ![name](address), any other file [name](address): the Markdown stays standard.
	export function insertFiles(items: { name: string; url: string; image?: boolean }[], position?: number) {
		if (!editor?.isEditable) return false;
		const nodes = items.flatMap(({ name, url, image }): JSONContent[] => {
			const text = name.replace(/[\[\]\\\r\n]/g, ' ').trim() || 'file';
			return image ?? fileKind(name) === 'image'
				? [{ type: 'image', attrs: { src: url, alt: text } }]
				: [{ type: 'text', text, marks: [{ type: 'link', attrs: { href: url } }] }, { type: 'text', text: ' ' }];
		});
		return place(nodes, position);
	}

	export function insertImages(images: { src: string; alt: string }[], position?: number) {
		if (!editor?.isEditable) return false;
		return place(images.map((attrs) => ({ type: 'image', attrs })), position);
	}

	function place(nodes: JSONContent[], position?: number) {
		if (!editor) return false;
		const selection = editor.state.selection;
		// The previous image can still be selected when somebody pastes the next one.
		if (position == null && selection instanceof NodeSelection && selection.node.type.name === 'image') position = selection.to;
		return position == null ? editor.commands.insertContent(nodes) : editor.commands.insertContentAt(Math.min(position, editor.state.doc.content.size), nodes);
	}

	function load(next: string) {
		if (!editor) return;
		loaded = next;
		editor.commands.setContent(asDoc(next), { emitUpdate: false });
		saved = textOf();
		empty = editor.isEmpty;
	}

	function receive(list: FileList | undefined, position?: number) {
		if (disabled || !onfiles || !list?.length) return false;
		onfiles(Array.from(list), position);
		return true;
	}

	onMount(() => {
		editor = new Editor({
			element,
			injectCSS: false,
			extensions: [
				...extensions.filter((extension) => extension.name !== 'starterKit'),
				StarterKit,
				SlashCommand.configure({ onChange: slashChange, onKey: slashKey })
			],
			editable: !disabled,
			editorProps: {
				attributes: { role: 'textbox', 'aria-multiline': 'true', 'aria-label': label, class: 'min-h-12 text-sm leading-6 outline-none ' + className },
				handleKeyDown: (_view, event) => {
					if (!mentionKey(event)) return false;
					event.preventDefault();
					return true;
				},
				// text copied from a document or a sheet comes with a picture of it: that stays text
				handlePaste: (_view, event) => !event.clipboardData?.types.includes('text/html') && receive(event.clipboardData?.files),
				handleDOMEvents: {
					drop: (view, event) => {
						const position = view.posAtCoords({ left: event.clientX, top: event.clientY })?.pos;
						if (!receive(event.dataTransfer?.files, position)) return false;
						event.preventDefault();
						return true;
					}
				}
			},
			onTransaction: () => rev++,
			onUpdate: () => {
				empty = editor?.isEmpty ?? true;
				oninput?.(textOf());
			},
			onBlur: () => {
				const now = textOf();
				if (now !== saved) {
					loaded = saved = now;
					onchange?.(now);
				} else if (value !== loaded && value !== now) {
					load(value);
				}
			}
		});
		editor.registerPlugin(fileViewPlugin({ files: () => files, removed: m.files_removed_note() }));
		load(value);
	});
	// the list of files changed: draw the links again
	$effect(() => {
		void files?.map((file) => `${file.id}:${file.size}`).join();
		void files?.length;
		void editor; // run again when the editor appears
		// the dispatch runs onTransaction, which does `rev++` (a read and a write): inside the effect that would make it depend on itself
		untrack(() => editor?.view.dispatch(editor.state.tr.setMeta(fileView, '').setMeta('addToHistory', false)));
	});
	$effect(() => {
		const next = value;
		if (editor && !editor.isFocused && next !== loaded && next !== textOf()) load(next);
	});
	$effect(() => editor?.setEditable(!disabled, false));
	onDestroy(() => editor?.destroy());
</script>

{#if toolbar && !disabled}
	<div class="mb-2 rounded-md border">
		<EditorToolbar {compact} {editor} {rev} onpick={pickFile} {onsummary} onlink={openLink} onundo={() => editor?.commands.undo()} onredo={() => editor?.commands.redo()} />
	</div>
{/if}
<DropZone disabled={disabled || !onfiles}>
	{#if mention}
		<ul id={mentionId} role="listbox" aria-label={m.mention_people()} class="absolute left-0 right-0 top-full z-20 mt-1 max-h-56 overflow-y-auto rounded-md border bg-popover p-1 text-sm shadow-md">
			{#each mention.options as p, i (p.user_id)}
				<!-- svelte-ignore a11y_click_events_have_key_events -- the keyboard works from the editor -->
				<li id="{mentionId}-{i}" role="option" aria-selected={i === mentionIndex} class="flex cursor-pointer items-center justify-between gap-3 rounded px-2 py-1.5 {i === mentionIndex ? 'bg-accent' : ''}" onmousedown={(e) => (e.preventDefault(), pickPerson(p))}>
					<span class="truncate">{p.name || p.email}</span>
					<span class="truncate text-xs text-muted-foreground">{p.email}</span>
				</li>
			{/each}
		</ul>
	{/if}
	{#if empty && placeholder}<span class="pointer-events-none absolute left-0 top-0 text-sm leading-6 text-muted-foreground" aria-hidden="true">{placeholder}</span>{/if}
	<div bind:this={element} class="description-editor"></div>
</DropZone>
{#if onfiles && !onpick}<input bind:this={picker} type="file" multiple class="hidden" tabindex="-1" aria-hidden="true" onchange={(e) => { const list = e.currentTarget.files; if (list?.length) receive(list); e.currentTarget.value = ''; }} />{/if}
{#if slash}<SlashMenu items={slashItems} index={slashIndex} onhighlight={(index) => (slashIndex = index)} anchor={slash.anchor} onpick={pick} />{/if}
{#if urlBox}<LinkBox {...urlBox} onsubmit={setLink} oncancel={() => { urlBox = null; editor?.commands.focus(); }} />{/if}
