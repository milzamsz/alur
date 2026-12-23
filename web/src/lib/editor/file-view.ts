import { Plugin, PluginKey } from '@tiptap/pm/state';
import { Decoration, DecorationSet } from '@tiptap/pm/view';
import { fileId, fileKind, formatSize, isGone } from '../files/kind.ts';

export const fileView = new PluginKey<Set<string>>('fileView');

type Known = { id: string; size: number };
type Props = {
	files: () => readonly Known[] | undefined; // undefined: the list is not loaded, so nothing can be said to be gone
	removed: string; // "File removed"
};

// Draws the links to uploaded files for the editor only; the text stays plain Markdown ([name](url) and ![name](url)).
// A media file gets a player under its line, any other file a card, and a file that is gone says so.
export function fileViewPlugin(props: Props) {
	return new Plugin<Set<string>>({
		key: fileView,
		// the addresses that answered an error when the browser asked for them
		state: {
			init: () => new Set<string>(),
			apply(tr, broken) {
				const id = tr.getMeta(fileView) as string | undefined;
				return id ? new Set(broken).add(id) : broken;
			}
		},
		props: {
			decorations(state) {
				const broken = fileView.getState(state) ?? new Set<string>();
				const files = props.files();
				const out: Decoration[] = [];
				let seen = new Set<string>(); // one player for a file, however its line is split into pieces
				state.doc.descendants((node, pos, parent) => {
					if (node.isTextblock) seen = new Set();
					if (node.type.name === 'image') {
						const id = fileId(node.attrs.src);
						if (id && isGone(id, files, broken)) {
							out.push(Decoration.node(pos, pos + node.nodeSize, { class: 'file-gone' }));
							out.push(Decoration.widget(pos, () => gone(props.removed, String(node.attrs.alt ?? '')), { side: -1, key: `gone:${id}:${pos}` }));
						}
						return;
					}
					const href = node.marks.find((mark) => mark.type.name === 'link')?.attrs.href;
					const id = node.isText ? fileId(href) : null;
					if (!id || !parent) return;
					if (isGone(id, files, broken)) {
						out.push(Decoration.inline(pos, pos + node.nodeSize, { class: 'file-card file-gone-link', 'data-note': props.removed }));
						return;
					}
					const size = files?.find((f) => f.id.toLowerCase() === id)?.size;
					out.push(Decoration.inline(pos, pos + node.nodeSize, { class: 'file-card', ...(size === undefined ? {} : { 'data-size': formatSize(size) }) }));
					const kind = fileKind(node.text ?? '');
					if ((kind === 'video' || kind === 'audio') && !seen.has(id)) {
						seen.add(id);
						out.push(Decoration.widget(state.doc.resolve(pos).end(), () => player(kind, String(href)), { side: 1, key: `player:${id}`, stopEvent: () => true, ignoreSelection: true }));
					}
				});
				return DecorationSet.create(state.doc, out);
			},
			// a card downloads on click; the text of a link is still reachable with the keyboard
			handleClick(view, _pos, event) {
				const link = (event.target as HTMLElement | null)?.closest?.('a');
				const id = fileId(link?.getAttribute('href'));
				if (!link || !id || isGone(id, props.files(), fileView.getState(view.state))) return false;
				window.open(link.getAttribute('href') ?? '', '_blank', 'noopener');
				return true;
			}
		},
		view(view) {
			// a picture whose address answered an error is gone, when no list of files says otherwise; a player that cannot play hides
			const onerror = (e: Event) => {
				const el = e.target as HTMLElement;
				if (el.classList?.contains('file-player')) return void el.classList.add('hidden');
				const id = el.tagName === 'IMG' ? fileId(el.getAttribute('src')) : null;
				if (id && !props.files()) view.dispatch(view.state.tr.setMeta(fileView, id).setMeta('addToHistory', false));
			};
			view.dom.addEventListener('error', onerror, true);
			return { destroy: () => view.dom.removeEventListener('error', onerror, true) };
		}
	});
}

function gone(text: string, alt: string) {
	const el = document.createElement('span');
	el.className = 'file-gone-note';
	el.contentEditable = 'false';
	el.textContent = alt ? `${alt} (${text})` : text;
	return el;
}

function player(kind: 'video' | 'audio', src: string) {
	const el = document.createElement(kind);
	el.controls = true;
	el.preload = 'metadata';
	el.src = src;
	el.className = 'file-player';
	el.contentEditable = 'false';
	return el;
}
