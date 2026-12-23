import { Plugin, PluginKey } from '@tiptap/pm/state';
import { Decoration, DecorationSet } from '@tiptap/pm/view';
import { mount, unmount } from 'svelte';
import ImagePlaceholder from './image-placeholder.svelte';

export const imagePlaceholder = new PluginKey<number | null>('imagePlaceholder');

export function imagePlaceholderPlugin(props: {
	onfile: (file: File) => Promise<boolean>;
	onlink: (url: string) => boolean;
	oncancel: () => void;
}) {
	return new Plugin<number | null>({
		key: imagePlaceholder,
		state: {
			init: () => null,
			apply(transaction, position) {
				const next = transaction.getMeta(imagePlaceholder) as number | null | undefined;
				if (next !== undefined) return next;
				if (position === null) return null;
				return transaction.mapping.map(position, -1);
			}
		},
		props: {
			decorations(state) {
				const position = imagePlaceholder.getState(state);
				if (position == null) return null;
				return DecorationSet.create(state.doc, [Decoration.widget(position, () => {
					const element = document.createElement('div');
					const component = mount(ImagePlaceholder, { target: element, props });
					widgets.set(element, () => void unmount(component));
					return element;
				}, {
					key: 'imagePlaceholder',
					stopEvent: () => true,
					destroy: (element) => widgets.get(element)?.()
				})]);
			}
		}
	});
}

const widgets = new WeakMap<Node, () => void>();
