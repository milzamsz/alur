// A load test of the collaboration server against a stand-in for Go: many pages, many editors on each, everyone typing.
//   node test/load.mjs [pages=20] [editors=10] [rounds=5]
// It measures how long a typed change takes to reach every other editor of the page, and the server's memory, and
// fails if a change never arrives or the slowest takes longer than LOAD_MAX_MS (default 3000). It is run by hand or on a
// schedule, not with the unit tests, because it takes seconds and its numbers depend on the machine.
import { createCollab, goClient } from '../src/collab.mjs';
import { editor, fakeGo, SECRET, until } from './helpers.mjs';

const [pages = 20, editors = 10, rounds = 5] = process.argv.slice(2).map(Number);
const maxMs = Number(process.env.LOAD_MAX_MS ?? 3000);
const uuid = (i) => '00000000-0000-4000-8000-' + String(i).padStart(12, '0');

const go = fakeGo();
await go.start();
const collab = createCollab({ go: goClient({ url: go.url, secret: SECRET }), secret: SECRET, recheckMs: 0, maxPerUser: 1000, debounce: 200, maxDebounce: 1000 });
const { port } = await collab.start();
const url = 'ws://127.0.0.1:' + port;

const t0 = Date.now();
const rooms = [];
for (let p = 0; p < pages; p++) {
	const page = uuid(p + 1);
	rooms.push({ page, eds: Array.from({ length: editors }, (_, e) => editor(url, go.token(`user-${p}-${e}`, { page }), { page })) });
}
const all = rooms.flatMap((r) => r.eds);
await until(() => all.every((e) => e.state.synced), 60_000, `all ${all.length} connections to sync`);
const connectMs = Date.now() - t0;

const lat = [];
for (let r = 0; r < rounds; r++) {
	await Promise.all(rooms.map(async (room, p) => {
		const writer = room.eds[r % editors];
		const mark = `r${r}p${p};`;
		const start = performance.now();
		writer.type(mark);
		for (const other of room.eds) if (other !== writer) {
			await until(() => other.text().includes(mark), maxMs * 4, `a change on page ${p} to reach everyone`);
			lat.push(performance.now() - start);
		}
	}));
}
lat.sort((a, b) => a - b);
const q = (f) => lat[Math.min(lat.length - 1, Math.floor(lat.length * f))];
const stored = go.updates.length;
const rssMb = Math.round(process.memoryUsage().rss / 1048576);
console.log(JSON.stringify({ pages, editors, connections: all.length, connect_ms: connectMs, changes: lat.length, p50_ms: Math.round(q(0.5)), p95_ms: Math.round(q(0.95)), max_ms: Math.round(lat.at(-1)), updates_stored: stored, rss_mb_client_and_server: rssMb }));

// Every typed change must converge on every page.
for (const room of rooms) {
	const texts = new Set(room.eds.map((e) => e.text()));
	if (texts.size !== 1) throw new Error(`page ${room.page} did not converge: ${texts.size} different texts`);
}
for (const e of all) e.destroy();
await collab.stop();
await go.stop();
if (lat.at(-1) > maxMs) {
	console.error(`the slowest change took ${Math.round(lat.at(-1))} ms, over ${maxMs} ms`);
	process.exit(1);
}
process.exit(0);
