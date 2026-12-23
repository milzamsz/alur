import type { NodeViewRenderer } from '@tiptap/core';
import { m } from '#lib/paraglide/messages.js';

export const mathView: NodeViewRenderer = ({ editor, node, getPos }) => {
	const inline = node.isInline;
	const dom = document.createElement(inline ? 'span' : 'div');
	dom.className = inline ? 'wiki-inline-math' : 'wiki-block-math';
	dom.contentEditable = 'false';
	const display = document.createElement(editor.isEditable ? 'button' : 'span');
	dom.append(display);
	if (display instanceof HTMLButtonElement) {
		display.type = 'button';
		display.title = m.editor_edit_equation();
		display.onclick = () => {
			const next = window.prompt(m.editor_edit_equation(), String(node.attrs.latex))?.trim();
			if (!next || next.includes('$') || !editor.isEditable) return;
			const position = getPos();
			if (typeof position !== 'number') return;
			editor.commands.command(({ tr }) => {
				tr.setNodeMarkup(position, undefined, { latex: next });
				return true;
			});
		};
	}

	const render = () => {
		const latex = String(node.attrs.latex);
		display.textContent = latex;
		void import('katex').then(({ default: katex }) => {
			if (node.attrs.latex === latex) katex.render(latex, display, { displayMode: !inline, output: 'mathml', trust: false, throwOnError: false });
		}).catch(() => {}); // Keep the readable formula if the renderer could not load.
	};
	render();
	return {
		dom,
		stopEvent: (event) => display instanceof HTMLButtonElement && event.target instanceof Node && display.contains(event.target),
		update(next) {
			if (next.type !== node.type) return false;
			const changed = next.attrs.latex !== node.attrs.latex;
			node = next;
			if (changed) render();
			return true;
		}
	};
};
