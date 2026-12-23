// The shape of a page, and how it is turned into Markdown and back. The web editor has the same file (web/src/lib/editor/schema.mjs;
// a test keeps the two equal), so what a browser writes the server can read. No interface code is in it, only the document types.
import { MarkdownManager } from '@tiptap/markdown';
import StarterKit from '@tiptap/starter-kit';
import { Table, TableRow, TableHeader, TableCell } from '@tiptap/extension-table';
import { TaskList, TaskItem } from '@tiptap/extension-list';
import Image from '@tiptap/extension-image';
import { createBlockMarkdownSpec, getSchema, Node } from '@tiptap/core';
import * as Y from 'yjs';
import { prosemirrorJSONToYXmlFragment, yXmlFragmentToProseMirrorRootNode } from '@tiptap/y-tiptap';

// The editor keeps its document in this fragment of the Yjs document, and says which format it is in a small map beside it.
export const FIELD = 'default';
export const FORMAT_KEY = 'format';
export const FORMAT = 2; // 1 (nothing written) was a paragraph for each line of Markdown; 2 is real nodes

// Adding node types requires a fresh client, even when existing Yjs snapshots still load unchanged.
export const EDITOR_VERSION = 3;

const calloutMarkdown = createBlockMarkdownSpec({ nodeName: 'callout', allowedAttributes: [] });
const Callout = Node.create({
	name: 'callout',
	group: 'block',
	content: 'block+',
	defining: true,
	parseHTML: () => [{ tag: 'div[data-callout]' }],
	renderHTML: () => ['div', { 'data-callout': '' }, 0],
	...calloutMarkdown,
	markdownTokenizer: {
		name: 'callout',
		level: 'block',
		start: (source) => source.search(/^:::callout[ \t]*$/m),
		tokenize(source, _tokens, lexer) {
			const opening = /^:::callout[ \t]*\n/.exec(source);
			if (!opening) return;
			let depth = 1;
			let fence;
			const body = source.slice(opening[0].length);
			for (const match of body.matchAll(/^[^\n]*$/gm)) {
				const line = match[0];
				const code = /^ {0,3}(`{3,}|~{3,})(.*)$/.exec(line);
				if (fence) {
					if (code?.[1].startsWith(fence) && !code[2].trim()) fence = undefined;
				} else if (code) {
					fence = code[1];
				} else if (/^:::callout[ \t]*$/.test(line)) {
					depth++;
				} else if (/^:::[ \t]*$/.test(line) && --depth === 0) {
					return {
						type: 'callout',
						raw: source.slice(0, opening[0].length + match.index + line.length),
						tokens: lexer.blockTokens(body.slice(0, match.index))
					};
				}
			}
		}
	},
	parseMarkdown(token, helpers) {
		const children = helpers.parseChildren(token.tokens ?? []);
		return helpers.createNode('callout', {}, children.length ? children : [{ type: 'paragraph' }]);
	}
});

const math = (name, pattern, inline = false) => Node.create({
	name,
	group: inline ? 'inline' : 'block',
	inline,
	atom: true,
	addAttributes: () => ({ latex: { default: '' } }),
	parseHTML: () => [{ tag: `[data-${name}]` }],
	renderHTML: ({ node }) => [inline ? 'span' : 'div', { [`data-${name}`]: '', latex: node.attrs.latex }, node.attrs.latex],
	markdownTokenizer: {
		name,
		level: inline ? 'inline' : 'block',
		start: (source) => source.search(pattern),
		tokenize(source) {
			const match = pattern.exec(source);
			if (match?.index !== 0) return;
			return { type: name, raw: match[0], latex: match[1] };
		}
	},
	parseMarkdown: (token, helpers) => helpers.createNode(name, { latex: token.latex }),
	renderMarkdown: (node) => inline ? `$${node.attrs.latex}$` : `$$\n${node.attrs.latex}\n$$`
});

const inlineMathPattern = /(?<![\\$])\$(?![\s$])((?:\\[^\n]|[^$\\\n])*?[^\s$\\])\$(?![\d$])/;
const InlineMath = math('inlineMath', inlineMathPattern, true);
const BlockMath = math('blockMath', /^\$\$[ \t]*\n([\s\S]*?)\n\$\$[ \t]*(?:\n|$)/m);

export const extensions = [
	StarterKit.configure({ undoRedo: false }), // the shared document has its own undo
	Table,
	TableRow,
	TableHeader,
	TableCell,
	TaskList,
	TaskItem.configure({ nested: true }),
	Image,
	Callout,
	InlineMath,
	BlockMath
];
export const schema = getSchema(extensions);
const manager = new MarkdownManager({ extensions });
// The page's text is read by people, search, the assistant and the API, so what is written for the editor's sake only is kept to
// what Markdown needs: the manager's default turns every "&", ">" and "<" into an entity and puts a backslash before every "_".
// Here only what would be read as markup is protected: marks that open or close emphasis, a backslash, a bracket, a tag, an entity.
manager.encodeTextForMarkdown = (text, node, parent) => {
	if ((parent && manager.codeTypes.has(parent.type)) || (node.marks || []).some((m) => manager.codeTypes.has(typeof m === 'string' ? m : m.type))) return text;
	return text
		.replace(/([\\`*[\]])/g, '\\$1')
		.replace(/(?<![A-Za-z0-9])_|_(?![A-Za-z0-9])/g, '\\_')
		.replace(new RegExp(inlineMathPattern.source, 'g'), (equation) => '\\' + equation)
		.replace(/^\$\$$/gm, '\\$\\$')
		.replace(/~~/g, '\\~\\~')
		.replace(/&(?=#?\w+;)/g, '&amp;')
		.replace(/<(?=[A-Za-z/!])/g, '&lt;');
};

export const markdownToJSON = (markdown) => manager.parse(String(markdown ?? ''));
// A link whose words are its address is written as the address.
export const jsonToMarkdown = (json) => manager.serialize(json).replace(/\[(https?:\/\/[^\]\s]+)\]\(\1\)/g, '$1');

// Writes Markdown into the document as nodes, in place of what the fragment holds.
export function writeMarkdown(doc, markdown, field = FIELD) {
	const fragment = doc.getXmlFragment(field);
	doc.transact(() => {
		if (fragment.length) fragment.delete(0, fragment.length);
		prosemirrorJSONToYXmlFragment(schema, markdownToJSON(markdown), fragment);
		doc.getMap('meta').set(FORMAT_KEY, FORMAT);
	});
}

// Reads the document back as Markdown. The reader tidies what it reads (it joins text that was split) by writing to the
// document, so it reads a copy: reading must never change the page that people are editing.
export function readMarkdown(doc, field = FIELD) {
	const copy = new Y.Doc();
	Y.applyUpdate(copy, Y.encodeStateAsUpdate(doc));
	const node = yXmlFragmentToProseMirrorRootNode(copy.getXmlFragment(field), schema);
	return jsonToMarkdown(node.toJSON()).replace(/\n{3,}/g, '\n\n').trim();
}

// A document that has no format written is the old kind: one paragraph for each line of Markdown, as plain text.
export const isLegacy = (doc) => doc.getMap('meta').get(FORMAT_KEY) !== FORMAT;
export function legacyText(doc, field = FIELD) {
	return doc
		.getXmlFragment(field)
		.toArray()
		.map((node) => (typeof node.toString === 'function' ? node.toString().replace(/<[^>]+>/g, '') : ''))
		.join('\n')
		.replace(/&lt;/g, '<')
		.replace(/&gt;/g, '>')
		.replace(/&amp;/g, '&');
}

// The old editor showed each line of the text as its own line, and drew a table, a block of code or a picture wherever one began,
// with or without a blank line round it. Markdown joins neighbouring lines into one paragraph and wants a blank line before a
// table. So that a page looks the same after it is made into nodes, blank lines are put where the old editor showed a break.
const kindOf = (line) => {
	if (/^\s*$/.test(line)) return 'blank';
	if (/^\|/.test(line)) return 'table';
	if (/^\s*([-*+]|\d+\.) /.test(line)) return 'list';
	if (/^>/.test(line)) return 'quote';
	if (/^#{1,6} /.test(line)) return 'heading';
	if (/^(---+|\*\*\*+)$/.test(line)) return 'rule';
	if (/^!\[[^\]]*\]\([^)]*\)$/.test(line)) return 'image';
	return 'plain';
};
export function legacyToMarkdown(text) {
	const out = [];
	let prev = 'blank';
	let fence = null;
	let dedent = 0; // a block of code in a list item is taken out of the list: the converter keeps only the first block of an item
	for (const line of String(text ?? '').split('\n')) {
		if (fence) {
			out.push(dedent ? line.replace(new RegExp('^ {0,' + dedent + '}'), '') : line);
			if (fence.test(line)) {
				fence = null;
				dedent = 0;
				prev = 'code';
			}
			continue;
		}
		const indented = /^(\s+)\S/.exec(line);
		const opens = /^\s*```/.test(line) ? /^\s*```/ : /^\s*\$\$\s*$/.test(line) ? /^\s*\$\$\s*$/ : null;
		// an indented line right after a list item belongs to that item: it is not a break of its own
		const inList = (prev === 'list' || prev === 'blank-after-list') && indented && !opens;
		const k = inList ? 'list' : opens ? 'code' : kindOf(line);
		const same = k === prev && (k === 'list' || k === 'table' || k === 'quote');
		if (k !== 'blank' && prev !== 'blank' && !same) out.push('');
		if (opens && indented) {
			dedent = indented[1].length;
			out.push(line.slice(dedent));
		} else out.push(line);
		prev = k;
		if (opens) fence = opens;
	}
	return out.join('\n');
}
