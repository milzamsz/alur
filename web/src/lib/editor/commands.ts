import type { Editor, Range } from '@tiptap/core';
import { m } from '#lib/paraglide/messages.js';
// the commands these add to the editor are known to the types once their packages are imported
import '@tiptap/starter-kit';
import '@tiptap/extension-table';
import '@tiptap/extension-list';
import '@tiptap/extension-image';

// The commands of the "/" menu for the node editor. Each one changes the document with the editor's own commands: no Markdown
// marks are typed. `ai` and `link` ask the page for more (a prompt, a search); `upload` opens the file picker.
export type Command = { id: string; label: string; group: string; keywords: string; icon: string; run?: (e: Editor, range: Range) => void; ai?: boolean; link?: 'work_item' | 'page'; upload?: 'image' | 'file' };

export function commands(): Command[] {
	const now = new Date();
	const today = now.toISOString().slice(0, 10);
	const time = now.toTimeString().slice(0, 5);
	const basics = m.sl_basics();
	const lists = m.sl_g_lists();
	const layout = m.sl_g_layout();
	const media = m.sl_g_media();
	const advanced = m.sl_g_advanced();
	const inline = m.sl_g_inline();
	const here = m.sl_g_plane();
	const at = (e: Editor, r: Range) => e.chain().focus().deleteRange(r);
	const heading = (level: 1 | 2 | 3 | 4 | 5 | 6) => (e: Editor, r: Range) => void at(e, r).setNode('heading', { level }).run();
	const c = (group: string, id: string, label: string, keywords: string, icon: string, run?: Command['run']): Command => ({ id, label, group, keywords, icon, run });
	return [
		c(basics, 'h1', m.sl_h1(), 'h1 heading title', 'H1', heading(1)),
		c(basics, 'h2', m.sl_h2(), 'h2 heading', 'H2', heading(2)),
		c(basics, 'h3', m.sl_h3(), 'h3 heading', 'H3', heading(3)),
		c(basics, 'h4', m.sl_h4(), 'h4 heading', 'H4', heading(4)),
		c(basics, 'h5', m.sl_h5(), 'h5 heading', 'H5', heading(5)),
		c(basics, 'h6', m.sl_h6(), 'h6 heading', 'H6', heading(6)),
		c(basics, 'text', m.sl_text(), 'text paragraph plain', 'Aa', (e, r) => void at(e, r).setParagraph().run()),
		c(basics, 'quote', m.sl_quote(), 'quote blockquote', '“', (e, r) => void at(e, r).setBlockquote().run()),
		c(layout, 'callout', m.sl_callout(), 'callout note tip highlight', '!', (e, r) => void at(e, r).toggleWrap('callout').run()),
		c(basics, 'divider', m.sl_divider(), 'divider line rule hr', '―', (e, r) => void at(e, r).setHorizontalRule().run()),
		c(lists, 'numbers', m.sl_numbers(), 'numbered list ol', '1.', (e, r) => void at(e, r).toggleOrderedList().run()),
		c(lists, 'bullets', m.sl_bullets(), 'bulleted list bullets ul', '•', (e, r) => void at(e, r).toggleBulletList().run()),
		c(lists, 'todo', m.sl_todo(), 'todo to-do task checklist checkbox', '☐', (e, r) => void at(e, r).toggleTaskList().run()),
		c(layout, 'table', m.sl_table(), 'table grid rows columns', '▦', (e, r) => void at(e, r).insertTable({ rows: 3, cols: 3, withHeaderRow: true }).run()),
		{ ...c(media, 'image', m.sl_image(), 'image picture photo', '🖼'), upload: 'image' },
		{ ...c(media, 'attachment', m.sl_attachment(), 'attachment file attach', '📎'), upload: 'file' },
		{ ...c(advanced, 'write-ai', m.sl_write_ai(), 'ai write generate draft assistant', '✨'), ai: true },
		{ ...c(here, 'link-work-item', m.sl_work_item(), 'work item issue task link reference', '▣'), link: 'work_item' as const },
		{ ...c(here, 'link-page', m.sl_page_link(), 'page wiki document link reference', '📄'), link: 'page' as const },
		c(advanced, 'code', m.sl_code(), 'code snippet block', '</>', (e, r) => void at(e, r).setCodeBlock().run()),
		c(advanced, 'math', m.editor_math(), 'math latex formula equation', '∑', (e, r) => void at(e, r).insertContent({ type: 'blockMath', attrs: { latex: 'x^2' } }).run()),
		c(inline, 'inline-math', m.editor_inline_math(), 'math latex formula equation', 'ƒ', (e, r) => void at(e, r).insertContent({ type: 'inlineMath', attrs: { latex: 'x^2' } }).run()),
		c(advanced, 'mermaid', m.sl_mermaid(), 'mermaid diagram flowchart graph', '⌥', (e, r) => void at(e, r).setCodeBlock({ language: 'mermaid' }).insertContent('graph TD\n  A --> B').run()),
		c(inline, 'emoji', m.sl_emoji(), 'emoji smile', '🙂', (e, r) => void at(e, r).insertContent('🙂').run()),
		c(inline, 'date', m.sl_today(), 'date today', '📅', (e, r) => void at(e, r).insertContent(today).run()),
		c(inline, 'time', m.sl_time(), 'time now clock', '🕐', (e, r) => void at(e, r).insertContent(time).run())
	];
}

export function filterCommands(all: Command[], query: string): Command[] {
	const q = query.trim().toLowerCase();
	if (!q) return all;
	return all.filter((c) => c.label.toLowerCase().includes(q) || c.keywords.includes(q));
}
