// A look-alike of the model API for the browser test: it answers from what it is sent, so the test needs no key.
import { createServer } from 'node:http';

createServer((req, res) => {
	let body = '';
	req.on('data', (c) => (body += c));
	req.on('end', () => {
		// The same fake speaking the OpenAI Chat Completions API, for a model a workspace brings itself.
		if (req.method === 'POST' && req.url === '/v1/chat/completions') {
			if (req.headers.authorization !== 'Bearer e2e-own-key') {
				res.writeHead(401).end('{}');
				return;
			}
			const q = /<question>(.*)<\/question>/s.exec(JSON.parse(body).messages?.[1]?.content ?? '')?.[1];
			res.writeHead(200, { 'content-type': 'application/json' }).end(JSON.stringify({ choices: [{ message: { content: 'Own model answers: ' + q } }] }));
			return;
		}
		if (req.method !== 'POST' || req.url !== '/v1/messages' || req.headers['x-api-key'] !== 'e2e-model-key') {
			res.writeHead(401).end('{}');
			return;
		}
		const { system, messages } = JSON.parse(body);
		const raw = messages?.[0]?.content ?? '';
		// a question with files arrives as blocks: the text, and an image or a document for each file
		const blocks = Array.isArray(raw) ? raw : [];
		const user = Array.isArray(raw) ? blocks.filter((b) => b.type === 'text').map((b) => b.text).join('\n') : raw;
		const seen = blocks.filter((b) => b.type === 'image' || b.type === 'document').map((b) => b.type + ':' + b.source?.media_type);
		let text = 'A short answer from the fake model.';
		if (system.includes('propose at most 5 actions')) text = JSON.stringify({ summary: 'One page and one sticky.', actions: [{ type: 'create_page', title: 'Plan from the fake model', content: '# Plan' }, { type: 'create_sticky', body: 'Remember the plan' }] });
		else if (system.includes('JSON object')) text = '{"priority":"high","duplicates":[],"reason":"The fake model thinks it matters."}';
		else if (system.includes('You write text for a page')) text = 'Written by the fake model.';
		else if (system.includes('Summarize')) text = 'Summary from the fake model.';
		else if (user.includes('<question>')) text = 'The fake model answers: ' + /<question>(.*)<\/question>/s.exec(user)?.[1] + (seen.length ? ' [saw ' + seen.join(', ') + ']' : '');
		res.writeHead(200, { 'content-type': 'application/json' }).end(JSON.stringify({ content: [{ type: 'text', text }] }));
	});
}).listen(18096, '127.0.0.1');
