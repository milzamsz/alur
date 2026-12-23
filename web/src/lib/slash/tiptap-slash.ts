import { Extension } from '@tiptap/core';
import { Plugin, PluginKey } from '@tiptap/pm/state';


// The "/" menu for the live editor of a page. It only watches where the cursor is and tells the page which command
// text is being typed; the page shows the menu and writes the command.
export type SlashAnchor = { contextElement: HTMLElement; getBoundingClientRect: () => DOMRect };
export type SlashState = { query: string; from: number; to: number; x: number; y: number; anchor: SlashAnchor };

function trigger(textBeforeCursor: string): { query: string; start: number } | null {
	const hit = /(^|\s)\/([\w-]*)$/.exec(textBeforeCursor);
	if (!hit) return null;
	const query = hit[2];
	return { query, start: textBeforeCursor.length - query.length - 1 };
}

export const SlashCommand = Extension.create<{ onChange: (s: SlashState | null) => void; onKey: (e: KeyboardEvent) => boolean }>({
	name: 'slashCommand',
	addOptions() {
		return { onChange: () => undefined, onKey: () => false };
	},
	addProseMirrorPlugins() {
		const { onChange, onKey } = this.options;
		return [
			new Plugin({
				key: new PluginKey('slashCommand'),
				view: () => ({
					update(view) {
						const { selection } = view.state;
						if (!selection.empty || !view.editable) return onChange(null);
						const $from = selection.$from;
						if ($from.parent.type.name !== 'paragraph') return onChange(null);
						const before = $from.parent.textBetween(0, $from.parentOffset, undefined, '￼');
						const t = trigger(before);
						if (!t) return onChange(null);
						const to = $from.pos;
						const from = to - (before.length - t.start);
						const c = view.coordsAtPos(to);
						onChange({
							query: t.query, from, to, x: c.left, y: c.bottom + 4,
							anchor: {
								contextElement: view.dom,
								getBoundingClientRect() {
									const { left, top, bottom } = view.coordsAtPos(view.state.selection.to);
									return new DOMRect(left, top, 0, bottom - top);
								}
							}
						});
					},
					destroy() {
						onChange(null);
					}
				}),
				props: { handleKeyDown: (_view, e) => onKey(e) }
			})
		];
	}
});
