<script lang="ts">
	import type { Snippet } from 'svelte';
	import PanelRightIcon from '@lucide/svelte/icons/panel-right';
	import { Button } from '#lib/components/ui/button';
	import { m } from '#lib/paraglide/messages.js';
	import { ApiError, client, ok } from '#lib/api';
	import { Editor, type JSONContent } from '@tiptap/core';
	import StarterKit from '@tiptap/starter-kit';
	import DragHandle from '@tiptap/extension-drag-handle';
	import { Markdown } from '@tiptap/markdown';
	import Collaboration from '@tiptap/extension-collaboration';
	import CollaborationCaret from '@tiptap/extension-collaboration-caret';
	import BubbleMenu from '@tiptap/extension-bubble-menu';
	import BoldIcon from '@lucide/svelte/icons/bold';
	import ItalicIcon from '@lucide/svelte/icons/italic';
	import StrikeIcon from '@lucide/svelte/icons/strikethrough';
	import CodeIcon from '@lucide/svelte/icons/code';
	import LinkIcon from '@lucide/svelte/icons/link-2';
	import { session } from '#lib/session.svelte';
	import { HocuspocusProvider } from '@hocuspocus/provider';
	import * as Y from 'yjs';
	import '../editor/editor.css';
	import { imagePlaceholder, imagePlaceholderPlugin } from '#lib/editor/image-placeholder';
	import { onDestroy, onMount, tick, untrack } from 'svelte';
	import { SlashCommand, type SlashState } from '#lib/slash/tiptap-slash';
	import { extensions as pageExtensions, EDITOR_VERSION } from '#lib/editor/schema.mjs';
	import { commands, filterCommands, type Command } from '#lib/editor/commands';
	import SlashMenu from '#lib/editor/edra/slash-command.svelte';
	import * as Tabs from '#lib/components/ui/tabs';
	import { tableEdgeControls } from '#lib/editor/edra/table-edge-controls';
	import EditorToolbar from '#lib/editor/edra/toolbar.svelte';
	import { mathView } from '#lib/editor/math-view';
	import LinkBox from '#lib/editor/link-box.svelte';
	import SummaryCard from './page-summary.svelte';
	import AiWrite from '#lib/slash/ai-write.svelte';
	import LinkSearch from '#lib/slash/link-search.svelte';
	import { fileStore } from '#lib/files/store.svelte';
	import { isRaster, linkName } from '#lib/files/kind';
	import UploadProgress from '#lib/files/upload-progress.svelte';
	import DropZone from '#lib/files/drop-zone.svelte';
	import { fileView, fileViewPlugin } from '#lib/editor/file-view';
	import { toast } from 'svelte-sonner';

	// Editing a page together with others. The page is real nodes (headings, lists, tables...) in a document everyone who has the page
	// open shares; its text, in Markdown, is kept by the server from that document. Go decides who may connect and whether they may
	// change anything: this only shows it.
	let { slug, page, onunavailable, heading }: { slug: string; page: string; onunavailable: () => void; heading: Snippet } = $props();

	export function appendMarkdown(markdown: string) {
		return !!editor?.isEditable && status === 'live' &&
			editor.commands.insertContentAt(editor.state.doc.content.size, markdown, { contentType: 'markdown' });
	}

	type Status = 'connecting' | 'live' | 'offline' | 'view-only' | 'revoked' | 'outdated' | 'error';
	let status = $state<Status>('connecting');
	// The small menu that follows a selection: the marks a person most often wants, without going up to the toolbar.
	let bubbleEl = $state<HTMLElement | undefined>();
	const bubbleItems = $derived([
		{ label: m.tb_bold(), icon: BoldIcon, act: () => editor?.chain().focus().toggleBold().run() },
		{ label: m.tb_italic(), icon: ItalicIcon, act: () => editor?.chain().focus().toggleItalic().run() },
		{ label: m.tb_strike(), icon: StrikeIcon, act: () => editor?.chain().focus().toggleStrike().run() },
		{ label: m.tb_code(), icon: CodeIcon, act: () => editor?.chain().focus().toggleCode().run() },
		{ label: m.sl_link(), icon: LinkIcon, act: () => openLink() }
	]);
	// Who else has the page open, from the live connection: a coloured initial each, in place of a line of text.
	let peers = $state<{ id: number; name: string; color: string }[]>([]);
	function watchPeers() {
		const aw = provider?.awareness;
		if (!aw) return;
		const read = () => {
			peers = [...aw.getStates().entries()]
				.filter(([id, st]) => id !== aw.clientID && st?.user?.name)
				.map(([id, st]) => ({ id, name: String(st.user.name), color: String(st.user.color || '#2563eb') }));
		};
		aw.on('change', read);
		read();
	}
	let element = $state<HTMLElement>();
	let editor: Editor | undefined;
	let provider: HocuspocusProvider | undefined;
	let ydoc: Y.Doc | undefined;
	let canEdit = $state(false);
	let stopped = false;
	let rev = $state(0); // moves with every change of the document or the selection, so the toolbar shows what the cursor is in
	let theEditor = $state<Editor | undefined>();

	let panelOpen = $state(false);
	const details = $derived.by(() => {
		void rev;
		const doc = theEditor?.state.doc;
		const headings: { position: number; level: number; text: string }[] = [];
		const assets: { position: number; text: string }[] = [];
		let paragraphs = 0;
		doc?.descendants((node, position) => {
			if (node.type.name === 'heading' && node.textContent.trim()) {
				headings.push({ position, level: Number(node.attrs.level), text: node.textContent });
			}
			if (node.type.name === 'paragraph' && node.textContent.trim()) paragraphs++;
			if (node.type.name === 'image') assets.push({ position, text: node.attrs.alt || m.tb_image() });
			const href = node.marks.find((mark) => mark.type.name === 'link')?.attrs.href;
			if (typeof href === 'string' && href.startsWith('/api/v2/') && href.includes('/files/')) {
				assets.push({ position, text: node.textContent });
			}
		});
		const text = doc?.textBetween(0, doc.content.size, ' ').trim() ?? '';
		return { headings, assets, paragraphs, words: text ? text.split(/\s+/).length : 0, characters: [...text].length };
	});

	function jump(position: number, text = false) {
		const target = editor?.view.nodeDOM(position) ?? editor?.view.domAtPos(position).node;
		if (text && editor?.isEditable) editor.commands.focus(position + 1, { scrollIntoView: false });
		const element = target instanceof HTMLElement ? target : target?.parentElement;
		element?.scrollIntoView({ block: 'center' });
	}

	// Files: one hidden picker for the toolbar and the "/" menu. A picture becomes a picture on the page, anything else a link.
	let picker = $state<HTMLInputElement | null>(null);
	function closeImagePlaceholder() {
		if (!editor) return;
		editor.view.dispatch(editor.state.tr.setMeta(imagePlaceholder, null));
		editor.commands.focus();
	}
	function pick(kind: 'image' | 'file') {
		if (kind === 'image' && editor?.isEditable) {
			const start = editor.state.selection.$from;
			const position = start.depth ? start.after(1) : start.pos;
			editor.view.dispatch(editor.state.tr.setMeta(imagePlaceholder, position));
		} else if (picker) {
			picker.accept = '';
			picker.click();
		}
	}
	function insertLinkedImage(value: string) {
		const position = editor && imagePlaceholder.getState(editor.state);
		if (!editor?.isEditable || position == null) return false;
		try {
			const url = new URL(value, location.origin);
			if (url.origin !== location.origin || !['http:', 'https:'].includes(url.protocol)) return false;
			if (!editor.commands.insertContentAt(position, { type: 'image', attrs: { src: url.href, alt: '' } })) return false;
			closeImagePlaceholder();
			return true;
		} catch {
			return false;
		}
	}
	// Files dropped, pasted or chosen go to the page and are linked where they landed: a picture as a picture, anything else as a link.
	const store = $derived(fileStore({ kind: 'page', ws: slug, id: page }));
	async function attach(list: File[], at?: number, placeholder = false) {
		const target = editor;
		if (!target || !canEdit || !list.length || (placeholder && !list.every(isRaster))) return false;
		const done = await store.upload(list, true);
		if (!done.length || editor !== target || !target.isEditable) return false;
		const nodes = done.flatMap((f): JSONContent[] => {
			const name = linkName(f.name);
			return isRaster({ name: f.name, type: f.type })
				? [{ type: 'image', attrs: { src: f.url, alt: name } }]
				: [{ type: 'text', text: name, marks: [{ type: 'link', attrs: { href: f.url } }] }, { type: 'text', text: ' ' }];
		});
		const position = placeholder ? imagePlaceholder.getState(target.state) : at == null ? at : Math.min(at, target.state.doc.content.size);
		if (placeholder && position == null) return false;
		const chain = target.chain().focus();
		const inserted = placeholder && position != null
			? chain.insertContentAt(position, nodes).run()
			: (position == null ? chain : chain.setTextSelection(position)).insertContent(nodes).run();
		if (placeholder && inserted) closeImagePlaceholder();
		return inserted;
	}
	let summaryOpen = $state(false);
	let slash = $state<SlashState | null>(null);
	let slashIndex = $state(0);
	// Escape closes the menu for the text it was open on; another change to that text (or to the editor) must not reopen it.
	let dismissed = '';
	const slashChange = (v: SlashState | null) => {
		slash = v && `${v.from}:${v.query}` === dismissed ? null : v;
		if (!v) dismissed = '';
	};
	const all = commands();
	const slashItems = $derived(slash ? filterCommands(all, slash.query) : []);
	$effect(() => {
		void slash?.query;
		slashIndex = 0;
	});
	// "Write with AI" asks for a prompt where the slash was, then writes the answer there.
	let aiBox = $state<{ at: number; x: number; y: number } | null>(null);
	let linkBox = $state<{ at: number; x: number; y: number; kind: 'work_item' | 'page' } | null>(null);
	let urlBox = $state<{ x: number; y: number; url: string } | null>(null);
	function openLink() {
		if (!editor || !canEdit) return;
		const c = editor.view.coordsAtPos(editor.state.selection.from);
		urlBox = { x: Math.min(c.left, window.innerWidth - 340), y: Math.min(c.bottom + 6, window.innerHeight - 140), url: String(editor.getAttributes('link').href ?? '') };
	}
	async function setLink(url: string) {
		urlBox = null;
		await tick();
		if (!editor) return;
		const chain = editor.chain().focus();
		if (!url) chain.extendMarkRange('link').unsetLink().run();
		else if (editor.state.selection.empty && !editor.isActive('link')) chain.insertContent({ type: 'text', text: url, marks: [{ type: 'link', attrs: { href: url } }] }).run();
		else chain.extendMarkRange('link').setLink({ href: url }).run();
	}
	function choose(c: Command) {
		if (!editor || !slash) return;
		const { from, to } = slash;
		if (c.ai) {
			// the place is read first: deleting the slash text ends the menu, which clears `slash`
			const box = { at: from, x: Math.min(slash.x, window.innerWidth - 340), y: Math.min(slash.y, window.innerHeight - 190) };
			editor.chain().focus().deleteRange({ from, to }).run();
			aiBox = box;
			slash = null;
			return;
		}
		if (c.link) {
			const box = { at: from, x: Math.min(slash.x, window.innerWidth - 340), y: Math.min(slash.y, window.innerHeight - 300), kind: c.link };
			editor.chain().focus().deleteRange({ from, to }).run();
			linkBox = box;
			slash = null;
			return;
		}
		if (c.upload) {
			editor.chain().focus().deleteRange({ from, to }).run();
			slash = null;
			pick(c.upload);
			return;
		}
		c.run?.(editor, { from, to });
		slash = null;
	}
	async function linkWrite(markdown: string) {
		if (!editor || !linkBox) return;
		const at = linkBox.at;
		linkBox = null;
		await tick(); // the search box is gone before the focus goes back, or its removal would take the focus with it
		editor?.chain().focus().insertContentAt(at, markdown, { contentType: 'markdown' }).run();
	}
	async function aiWrite(text: string) {
		if (!editor || !aiBox) return;
		const at = aiBox.at;
		aiBox = null;
		await tick();
		editor?.chain().focus().insertContentAt(at, text, { contentType: 'markdown' }).run();
	}
	function slashKey(e: KeyboardEvent): boolean {
		if (!slash) return false;
		if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
			const n = Math.max(slashItems.length, 1);
			slashIndex = (slashIndex + (e.key === 'ArrowDown' ? 1 : n - 1)) % n;
			return true;
		}
		if ((e.key === 'Enter' || e.key === 'Tab') && slashItems[slashIndex]) {
			choose(slashItems[slashIndex]);
			return true;
		}
		if (e.key === 'Escape') {
			dismissed = `${slash.from}:${slash.query}`;
			slash = null;
			return true;
		}
		return false;
	}

	// Reasons sent by the collaboration server (see collab/src/collab.mjs).
	const RESET = 'document reset';
	const REVOKED = 'access revoked';
	const OUTDATED = 'editor outdated';

	const token = () => ok(client.POST('/api/v2/workspaces/{ws}/pages/{id}/collab-token', { params: { path: { ws: slug, id: page } } }));

	function stop() {
		editor?.destroy();
		provider?.destroy();
		ydoc?.destroy();
		editor = provider = ydoc = undefined;
		theEditor = undefined;
	}

	async function start() {
		stop();
		let first;
		try {
			first = await token();
		} catch (e) {
			if (e instanceof ApiError && e.status === 404) return onunavailable(); // live editing is off here: the plain editor
			status = 'error';
			return;
		}
		if (stopped || !element) return;
		const highlightedCode = await import('#lib/editor/highlighted-code').then((module) => module.default).catch(() => undefined);
		if (stopped || !element) return;
		canEdit = first.can_edit;
		ydoc = new Y.Doc();
		const url = (location.protocol === 'https:' ? 'wss:' : 'ws:') + '//' + location.host + '/collab';
		provider = new HocuspocusProvider({
			url: url + '?format=' + EDITOR_VERSION, // the server lets in only editors that speak the format of the document
			name: 'page:' + page,
			document: ydoc,
			// Asked again at every (re)connection: a token lives two minutes and only starts a connection.
			token: async () => (await token()).token,
			onSynced: () => (status = canEdit ? 'live' : 'view-only'),
			onStatus: ({ status: s }) => {
				if (s === 'connected') status = canEdit ? 'live' : 'view-only';
				else if (s === 'disconnected') status = 'offline';
			},
			onAuthenticationFailed: ({ reason }) => {
				stop();
				status = reason === OUTDATED ? 'outdated' : 'revoked';
			},
			onClose: ({ event }) => {
				if (event?.reason === REVOKED) {
					status = 'revoked';
					stop();
				} else if (event?.reason === RESET) {
					// The page's text was changed another way: what this browser holds is out of date. Start again from the
					// new text rather than reconnect, which would merge the old document with the new one.
					status = 'connecting';
					void start();
				}
			}
		});
		watchPeers();
		// "+" beside a block: an empty block takes the "/" itself, any other gets a new one below, and the command menu opens.
		let handleNode: import('@tiptap/pm/model').Node | null = null;
		const addBlockBelow = () => {
			const current = editor;
			if (!current || !handleNode) return;
			let at = -1;
			current.state.doc.descendants((node, pos) => {
				if (at >= 0) return false;
				if (node === handleNode) at = pos;
				return at < 0;
			});
			if (at < 0) return;
			const empty = handleNode.type.name === 'paragraph' && handleNode.content.size === 0;
			const chain = current.chain().focus();
			if (empty) chain.insertContentAt(at + 1, '/').run();
			else chain.insertContentAt(at + handleNode.nodeSize, { type: 'paragraph', content: [{ type: 'text', text: '/' }] }).run();
		};
		editor = new Editor({
			element,
			injectCSS: false, // the editor's few rules are in editor.css: a style element it adds itself would need the page policy opened up
			extensions: [
				...pageExtensions.flatMap((extension) => {
					if (extension.name === 'starterKit') return [];
					if (extension.name === 'inlineMath' || extension.name === 'blockMath') return [extension.extend({ addNodeView: () => mathView })];
					return [extension];
				}),
				StarterKit.configure({ codeBlock: highlightedCode ? false : {}, undoRedo: false }),
				...(highlightedCode ? [highlightedCode] : []),
				...(canEdit ? [DragHandle.configure({
					computePositionConfig: { placement: 'left-start' },
					// The block the handle is beside, for the "+" button.
					onNodeChange: ({ node }) => (handleNode = node),
					render() {
						const handle = document.createElement('div');
						handle.className = 'wiki-block-handle';
						handle.style.visibility = 'hidden';
						const add = document.createElement('button');
						add.type = 'button';
						add.className = 'wiki-block-add';
						add.setAttribute('aria-label', m.wiki_add_block());
						add.title = m.wiki_add_block();
						add.innerHTML = '<svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><path d="M12 5v14M5 12h14"/></svg>';
						// The handle is draggable; a press on the button must stay a click.
						add.draggable = false;
						add.addEventListener('mousedown', (event) => event.stopPropagation());
						add.addEventListener('click', (event) => {
							event.preventDefault();
							addBlockBelow();
						});
						const grip = document.createElement('span');
						grip.className = 'wiki-block-grip';
						grip.setAttribute('aria-hidden', 'true');
						grip.innerHTML = '<svg viewBox="0 0 24 24" width="16" height="16" fill="currentColor" aria-hidden="true"><circle cx="9" cy="6" r="1.6"/><circle cx="15" cy="6" r="1.6"/><circle cx="9" cy="12" r="1.6"/><circle cx="15" cy="12" r="1.6"/><circle cx="9" cy="18" r="1.6"/><circle cx="15" cy="18" r="1.6"/></svg>';
						handle.append(add, grip);
						return handle;
					}
				})] : []),
				Markdown,
				Collaboration.configure({ document: ydoc }),
				SlashCommand.configure({ onChange: slashChange, onKey: slashKey }),
				BubbleMenu.configure({ element: bubbleEl, shouldShow: ({ editor: e }) => canEdit && !e.state.selection.empty && e.state.selection.$from.sameParent(e.state.selection.$to) && !e.isActive('codeBlock') }),
				// Where the others are. The server replaces the name and colour with its own, so this is only a first guess.
				CollaborationCaret.configure({ provider, user: { name: session.me?.name ?? '', color: '#2563eb' } })
			],
			editable: canEdit,
			onTransaction: () => rev++,
			editorProps: {
				attributes: {
					role: 'textbox',
					'aria-multiline': 'true',
					'aria-label': m.pg_text_label(),
					class: 'min-h-[60vh] w-full max-w-3xl text-sm leading-7 outline-none'
				},
				handlePaste(_view, event) {
					// text copied from a document or a sheet comes with a picture of it: that stays text
					const list = [...(event.clipboardData?.files ?? [])];
					if (!list.length || !canEdit || event.clipboardData?.types.includes('text/html')) return false;
					void attach(list);
					return true;
				},
				handleDrop(view, event) {
					const list = [...((event as DragEvent).dataTransfer?.files ?? [])];
					if (!list.length || !canEdit) return false;
					event.preventDefault();
					void attach(list, view.posAtCoords({ left: (event as DragEvent).clientX, top: (event as DragEvent).clientY })?.pos);
					return true;
				}
			}
		});
		if (canEdit) editor.registerPlugin(tableEdgeControls());
		editor.registerPlugin(imagePlaceholderPlugin({
			onfile: (file) => attach([file], undefined, true),
			onlink: insertLinkedImage,
			oncancel: closeImagePlaceholder
		}));
		editor.registerPlugin(fileViewPlugin({ files: () => (store.loaded ? store.items : undefined), removed: m.files_removed_note() }));
		theEditor = editor;
	}
	// the list of files changed: draw the links again
	$effect(() => {
		void store.items.map((file) => file.id).join();
		void store.loaded;
		void theEditor; // run again when the editor appears
		// onTransaction does `rev++` (a read and a write): untracked, or the effect would depend on itself
		untrack(() => theEditor?.view.dispatch(theEditor.state.tr.setMeta(fileView, '').setMeta('addToHistory', false)));
	});

	onMount(() => {
		void start();
	});
	onDestroy(() => {
		stopped = true;
		stop();
	});

	const label = $derived(
		{ connecting: m.collab_connecting(), live: m.collab_live(), offline: m.collab_offline(), 'view-only': m.collab_view_only(), revoked: m.collab_revoked(), outdated: m.collab_outdated(), error: m.collab_error() }[status]
	);
</script>

<div class="flex min-w-0 flex-col" data-testid="collab-editor" data-status={status}>
	{#if status === 'live' || status === 'view-only'}
		<div class="sticky top-0 z-10 flex min-w-0 items-center gap-1 border-b bg-background px-2 sm:px-4">
			<div class="min-w-0 flex-1">
				{#if status === 'live'}
					<EditorToolbar editor={theEditor} {rev} onlink={openLink} onpick={pick} onundo={() => editor?.commands.undo()} onredo={() => editor?.commands.redo()} onsummary={() => (summaryOpen = !summaryOpen)} />
				{/if}
			</div>
			<Button size="icon-sm" variant="ghost" aria-expanded={panelOpen} title={m.collab_contents()} onclick={() => (panelOpen = !panelOpen)}><PanelRightIcon class="size-4" aria-hidden="true" /><span class="sr-only">{m.collab_contents()}</span></Button>
		</div>
	{/if}
	<input bind:this={picker} type="file" multiple class="hidden" tabindex="-1" aria-hidden="true" onchange={(e) => { const list = [...(e.currentTarget.files ?? [])]; e.currentTarget.value = ''; if (list.length) void attach(list); }} />
	<div class="flex flex-col gap-4 px-4 py-7 sm:px-8 md:py-12 lg:flex-row">
		<div class="min-w-0 flex-1 lg:order-first">
			<div class="mx-auto max-w-3xl">
			{@render heading()}
			{#if summaryOpen}<SummaryCard {slug} {page} onclose={() => (summaryOpen = false)} />{/if}
			<div class="mb-3 flex min-h-6 items-center gap-2 text-xs text-muted-foreground" role="status" data-testid="collab-status">
				{#if status === 'live' && peers.length}
					<ul class="flex -space-x-1.5" aria-label={m.collab_here()} data-testid="collab-peers">
						{#each peers.slice(0, 5) as p (p.id)}<li class="grid size-6 place-items-center rounded-full text-[10px] font-semibold text-white ring-2 ring-background" style="background:{p.color}" title={p.name}><span aria-hidden="true">{p.name.trim().slice(0, 1).toUpperCase()}</span><span class="sr-only">{p.name}</span></li>{/each}
					</ul>
					<span>{m.collab_here_count({ count: peers.length })}</span>
				{:else if status !== 'live'}
					{label}
				{:else}
					<span class="sr-only">{label}</span>
				{/if}
			</div>
			{#if status === 'outdated'}
				<Button size="sm" variant="outline" class="mb-3 self-start" onclick={() => location.reload()}>{m.collab_reload()}</Button>
			{/if}
			<div bind:this={bubbleEl} class="absolute z-20 flex gap-0.5 rounded-md border bg-popover p-1 shadow-md" style="visibility:hidden" role="toolbar" aria-label={m.collab_selection_menu()} data-testid="selection-menu">
				{#each bubbleItems as it (it.label)}
					<button type="button" class="grid size-7 place-items-center rounded hover:bg-accent" aria-label={it.label} title={it.label} onmousedown={(e) => e.preventDefault()} onclick={it.act}><it.icon class="size-3.5" /></button>
				{/each}
			</div>
			<DropZone disabled={!canEdit || status !== 'live'} class={{ hidden: status === 'revoked' || status === 'outdated' }}>
				<div bind:this={element} class="relative"></div>
			</DropZone>
			<UploadProgress live={false} uploading={store.uploading} />
			</div>
		</div>
		{#if panelOpen && (status === 'live' || status === 'view-only')}
			<aside class="order-first self-start w-full rounded-lg border bg-muted/25 p-3 lg:order-last lg:w-60" aria-label={m.collab_contents()}>
				<Tabs.Root value="outline">
					<Tabs.List class="w-full">
						<Tabs.Trigger value="outline">{m.pg_panel_outline()}</Tabs.Trigger>
						<Tabs.Trigger value="info">{m.pg_panel_info()}</Tabs.Trigger>
						<Tabs.Trigger value="assets">{m.pg_panel_assets()}</Tabs.Trigger>
					</Tabs.List>
					<Tabs.Content value="outline">
						<ul class="max-h-56 space-y-1 overflow-y-auto py-2 text-sm">
							{#each details.headings as heading (heading.position)}
								<li style:padding-inline-start={(heading.level - 1) * 0.5 + 'rem'}>
									<button type="button" class="w-full break-words rounded px-2 py-1 text-start hover:bg-accent" onclick={() => jump(heading.position, true)}>{heading.text}</button>
								</li>
							{:else}<li class="px-2 text-muted-foreground">{m.pg_panel_no_headings()}</li>{/each}
						</ul>
					</Tabs.Content>
					<Tabs.Content value="info">
						<dl class="space-y-2 p-2 text-sm">
							<div class="flex justify-between"><dt>{m.pg_panel_words()}</dt><dd>{details.words}</dd></div>
							<div class="flex justify-between"><dt>{m.pg_panel_characters()}</dt><dd>{details.characters}</dd></div>
							<div class="flex justify-between"><dt>{m.pg_panel_paragraphs()}</dt><dd>{details.paragraphs}</dd></div>
						</dl>
					</Tabs.Content>
					<Tabs.Content value="assets">
						<ul class="max-h-56 space-y-1 overflow-y-auto py-2 text-sm">
							{#each details.assets as asset (asset.position)}
								<li><button type="button" class="w-full truncate rounded px-2 py-1 text-start hover:bg-accent" onclick={() => jump(asset.position)}>{asset.text}</button></li>
							{:else}<li class="px-2 text-muted-foreground">{m.pg_panel_no_assets()}</li>{/each}
						</ul>
					</Tabs.Content>
				</Tabs.Root>
			</aside>
		{/if}
	</div>

	{#if linkBox}<LinkSearch {slug} kind={linkBox.kind} x={linkBox.x} y={linkBox.y} onpick={linkWrite} oncancel={() => { linkBox = null; editor?.commands.focus(); }} />{/if}
	{#if aiBox}<AiWrite {slug} {page} x={aiBox.x} y={aiBox.y} onwrite={aiWrite} oncancel={() => { aiBox = null; editor?.commands.focus(); }} />{/if}
	{#if slash}<SlashMenu items={slashItems} index={slashIndex} onhighlight={(index) => (slashIndex = index)} anchor={slash.anchor} onpick={choose} />{/if}
	{#if urlBox}<LinkBox x={urlBox.x} y={urlBox.y} url={urlBox.url} onsubmit={setLink} oncancel={() => { urlBox = null; editor?.commands.focus(); }} />{/if}
</div>

