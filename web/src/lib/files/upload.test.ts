// @ts-nocheck -- runs under node:test, and this project carries no node typings
import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { MAX_BYTES, uploadFiles } from './upload.ts';

const file = (name) => new File(['abc'], name, { type: 'application/pdf' });
const sized = (name, size) => {
	const f = new File(['abc'], name);
	Object.defineProperty(f, 'size', { value: size });
	return f;
};

// a mocked client and a mocked bucket
function mock({ fail = () => false, off = () => false, putOk = () => true } = {}) {
	const calls = { request: [], complete: [], put: [] };
	let running = 0;
	let peak = 0;
	return {
		calls,
		peak: () => peak,
		api: {
			async request(f, embed) {
				running++;
				peak = Math.max(peak, running);
				calls.request.push({ name: f.name, embed });
				await new Promise((r) => setTimeout(r, 1));
				if (off(f)) throw Object.assign(new Error('off'), { status: 503 });
				if (fail(f)) throw new Error('boom');
				return { id: 'id-' + f.name, upload: { url: 'https://bucket/' + f.name, method: 'PUT', headers: { 'Content-Type': 'application/pdf' } } };
			},
			async complete(id) {
				running--;
				calls.complete.push(id);
				return { id, name: id.slice(3), size: 3, type: 'application/pdf', url: '/u/' + id, embedded: true };
			}
		},
		put: async (url, init) => {
			calls.put.push({ url, method: init.method, headers: init.headers });
			return { ok: putOk(url) };
		}
	};
}

describe('uploadFiles', () => {
	it('requests, puts to the bucket with the headers it was given, completes, and keeps the order', async () => {
		const k = mock();
		const r = await uploadFiles(k.api, [file('a.pdf'), file('b.pdf')], { embed: true, room: 10, put: k.put });
		assert.deepEqual(r.done.map((d) => d.id), ['id-a.pdf', 'id-b.pdf']);
		assert.deepEqual(r.failed, []);
		assert.deepEqual(k.calls.request.map((c) => c.embed), [true, true]);
		assert.deepEqual(k.calls.put[0], { url: 'https://bucket/a.pdf', method: 'PUT', headers: { 'Content-Type': 'application/pdf' } });
	});
	it('does not ask the server to embed what the Files button adds', async () => {
		const k = mock();
		await uploadFiles(k.api, [file('a.pdf')], { embed: false, room: 10, put: k.put });
		assert.equal(k.calls.request[0].embed, false);
	});
	it('refuses a file over 25 MB without asking the server', async () => {
		const k = mock();
		const big = sized('big.zip', MAX_BYTES + 1);
		const r = await uploadFiles(k.api, [big, file('ok.pdf')], { embed: true, room: 10, put: k.put });
		assert.deepEqual(r.failed.map((f) => [f.file.name, f.reason]), [['big.zip', 'size']]);
		assert.deepEqual(r.done.map((d) => d.id), ['id-ok.pdf']);
		assert.deepEqual(k.calls.request.map((c) => c.name), ['ok.pdf']);
		const exact = await uploadFiles(k.api, [sized('edge.bin', MAX_BYTES)], { embed: true, room: 1, put: k.put });
		assert.equal(exact.done.length, 1);
	});
	it('takes only as many files as there is room for', async () => {
		const k = mock();
		const r = await uploadFiles(k.api, [file('a'), file('b'), file('c')], { embed: true, room: 2, put: k.put });
		assert.deepEqual(r.done.map((d) => d.id), ['id-a', 'id-b']);
		assert.deepEqual(r.failed.map((f) => [f.file.name, f.reason]), [['c', 'count']]);
	});
	it('says storage is off on a 503 and leaves the other files alone', async () => {
		const k = mock({ off: (f) => f.name === 'b' });
		const r = await uploadFiles(k.api, [file('a'), file('b'), file('c')], { embed: true, room: 10, put: k.put, concurrency: 1 });
		assert.deepEqual(r.failed.map((f) => [f.file.name, f.reason]), [['b', 'off']]);
		assert.deepEqual(r.done.map((d) => d.id), ['id-a', 'id-c']);
	});
	it('keeps going when one fails: at the server, or at the bucket', async () => {
		const k = mock({ fail: (f) => f.name === 'a', putOk: (url) => !url.endsWith('/b') });
		const r = await uploadFiles(k.api, [file('a'), file('b'), file('c')], { embed: true, room: 10, put: k.put });
		assert.deepEqual(r.failed.map((f) => [f.file.name, f.reason]).sort(), [['a', 'error'], ['b', 'error']]);
		assert.deepEqual(r.done.map((d) => d.id), ['id-c']);
		assert.deepEqual(k.calls.complete, ['id-c']); // a file that did not reach the bucket is never completed
	});
	it('uploads at most three at a time', async () => {
		const k = mock();
		const names = ['1', '2', '3', '4', '5', '6', '7'];
		const r = await uploadFiles(k.api, names.map((n) => file(n)), { embed: true, room: 10, put: k.put });
		assert.equal(r.done.length, 7);
		assert.ok(k.peak() <= 3 && k.peak() >= 2, 'peak ' + k.peak());
	});
	it('reports the state of each file', async () => {
		const k = mock({ fail: (f) => f.name === 'b' });
		const seen = [];
		await uploadFiles(k.api, [file('a'), file('b')], { embed: true, room: 10, put: k.put, concurrency: 1, onstate: (f, s) => seen.push(f.name + ':' + s) });
		assert.deepEqual(seen, ['a:start', 'a:done', 'b:start', 'b:failed']);
	});
});
