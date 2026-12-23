import { readFileSync } from 'node:fs';
import { execSync } from 'node:child_process';
import * as Y from 'yjs';
import { legacyToMarkdown, writeMarkdown, readMarkdown } from '../src/schema.mjs';

// Runs every Markdown file under a directory through the old-lines-to-nodes conversion and back, and lists the files whose text
// changed beyond whitespace, escapes and bare addresses. Use it on real page texts (one .md file per page) before a release:
//   node scripts/corpus.mjs <directory>
const root = process.argv[2];
if (!root) {
	console.error('usage: node scripts/corpus.mjs <directory of .md files>');
	process.exit(2);
}
const files = execSync('find ' + JSON.stringify(root) + " -name '*.md' -not -path '*/node_modules/*' -not -path '*/.git/*' -size -200k", { encoding: 'utf8' }).trim().split('\n');
const norm = (s) => s.replace(/&gt;/g, '>').replace(/&lt;/g, '<').replace(/&amp;/g, '&').replace(/\\([_*\[\]|~#`<>])/g, '$1').replace(/\[(https?:[^\]]+)\]\(\1\)/g, '$1').replace(/\r/g, '').replace(/[ \t]+$/gm, '').replace(/\n{2,}/g, '\n').replace(/\|[ \t-:]+(?=\|)/g, '|').replace(/^[ \t]+/gm, '').replace(/[ \t]+/g, ' ').trim();
let bad = 0, total = 0;
for (const f of files) {
	const src = readFileSync(f, 'utf8');
	total++;
	// the old editor kept a page as lines; what Go stored was the text, so the same text goes in
	const d = new Y.Doc();
	try { writeMarkdown(d, legacyToMarkdown(src)); } catch (e) { console.log('THROW', f, e.message); bad++; continue; }
	const out = readMarkdown(d);
	const a = norm(src), b = norm(out);
	if (a !== b) {
		bad++;
		const al = a.split('\n'), bl = b.split('\n');
		let i = 0; while (i < al.length && al[i] === bl[i]) i++;
		console.log('DIFF', f, '\n   src:', JSON.stringify(al[i]?.slice(0, 110)), '\n   out:', JSON.stringify(bl[i]?.slice(0, 110)));
	}
}
console.log({ total, bad });
