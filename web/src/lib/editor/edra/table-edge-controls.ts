import { Plugin } from '@tiptap/pm/state';
import { addColumn, addRow, isInTable, selectedRect } from '@tiptap/pm/tables';
import { Decoration, DecorationSet } from '@tiptap/pm/view';
import { m } from '#lib/paraglide/messages.js';

export function tableEdgeControls() {
	return new Plugin({
		props: {
			decorations(state) {
				if (!isInTable(state)) return null;
				const { table, tableStart } = selectedRect(state);
				return DecorationSet.create(state.doc, [
					Decoration.widget(tableStart + table.nodeSize - 1, (view) => {
						const controls = document.createElement('div');
						controls.className = 'flex gap-1 pb-2';
						for (const [label, axis] of [[m.editor_append_row(), 'row'], [m.editor_append_column(), 'column']]) {
							const button = document.createElement('button');
							button.type = 'button';
							button.className = 'rounded border bg-muted/50 px-2 py-1 text-xs text-muted-foreground hover:bg-accent hover:text-foreground';
							button.textContent = label;
							button.addEventListener('mousedown', (event) => event.preventDefault());
							button.addEventListener('click', () => {
								if (!view.editable || !isInTable(view.state)) return;
								const rect = selectedRect(view.state);
								const tr = view.state.tr;
								if (axis === 'row') addRow(tr, rect, rect.map.height);
								else addColumn(tr, rect, rect.map.width);
								view.dispatch(tr);
								view.focus();
							});
							controls.append(button);
						}
						return controls;
					}, { key: 'table-edge-controls', stopEvent: () => true })
				]);
			}
		}
	});
}
