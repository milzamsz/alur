import CodeBlockLowlight from '@tiptap/extension-code-block-lowlight';
import { common, createLowlight } from 'lowlight';
import { m } from '#lib/paraglide/messages.js';

// The shared schema uses the same codeBlock node without browser decorations.
export default CodeBlockLowlight.extend({
	addNodeView() {
		return ({ node }) => {
			const dom = document.createElement('div');
			const pre = document.createElement('pre');
			const contentDOM = document.createElement('code');
			const preview = document.createElement('div');
			const image = document.createElement('img');
			const error = document.createElement('p');
			preview.className = 'wiki-diagram';
			preview.contentEditable = 'false';
			image.alt = m.editor_diagram();
			error.textContent = m.editor_diagram_error();
			error.setAttribute('role', 'status');
			pre.append(contentDOM);
			dom.append(pre, preview);

			let timer: ReturnType<typeof setTimeout>;
			let revision = 0;
			const updatePreview = () => {
				clearTimeout(timer);
				const current = ++revision;
				const { language } = node.attrs;
				const source = node.textContent.trim();
				contentDOM.className = language ? 'language-' + language : '';
				preview.hidden = language !== 'mermaid' || !source;
				preview.replaceChildren();
				if (preview.hidden) return;
				timer = setTimeout(async () => {
					try {
						if (source.length > 20_000) throw new Error('Diagram text is too long');
						const { renderAsync } = await import('pele/lazy');
						if (current !== revision) return;
						const { svg } = await renderAsync(source);
						if (current !== revision) return;
						// SVG in an image cannot execute scripts or load external resources.
						image.src = 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(svg);
						preview.replaceChildren(image);
					} catch {
						if (current === revision) preview.replaceChildren(error);
					}
				}, 200);
			};
			updatePreview();
			return {
				dom,
				contentDOM,
				ignoreMutation: ({ target, type }) => type !== 'selection' && !contentDOM.contains(target),
				update(next) {
					if (next.type !== node.type) return false;
					const changed = next.attrs.language !== node.attrs.language || next.textContent !== node.textContent;
					node = next;
					if (changed) updatePreview();
					return true;
				},
				destroy() {
					clearTimeout(timer);
					revision++;
				}
			};
		};
	}
}).configure({ lowlight: createLowlight(common) });
