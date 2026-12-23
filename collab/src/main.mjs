// Starts the collaboration server from the environment:
//   GO_URL                   where the Go server answers (default http://127.0.0.1:8090)
//   COLLAB_INTERNAL_SECRET   the shared secret for the internal API (required, at least 32 characters)
//   COLLAB_PORT              where to listen (default 8091)
//   COLLAB_ADDRESS           the address to listen on (default 127.0.0.1: put a proxy in front, with TLS)
//   COLLAB_MAX_PER_USER      open document connections one person may hold (default 20)
//   COLLAB_RECHECK_MS        how often an open connection's access is confirmed with Go (default 30000)
import { createCollab, goClient } from './collab.mjs';

const secret = process.env.COLLAB_INTERNAL_SECRET ?? '';
if (secret.length < 32) {
	console.error('COLLAB_INTERNAL_SECRET is required and must be at least 32 characters');
	process.exit(1);
}
const collab = createCollab({
	go: goClient({ url: process.env.GO_URL ?? 'http://127.0.0.1:8090', secret }),
	secret,
	port: Number(process.env.COLLAB_PORT ?? 8091),
	address: process.env.COLLAB_ADDRESS ?? '127.0.0.1',
	recheckMs: Number(process.env.COLLAB_RECHECK_MS ?? 30_000),
	maxPerUser: Number(process.env.COLLAB_MAX_PER_USER ?? 20),
	log: (...a) => console.error('collab:', ...a)
});
const address = await collab.start();
console.log(JSON.stringify({ msg: 'collaboration server listening', address }));
for (const sig of ['SIGINT', 'SIGTERM']) {
	process.once(sig, async () => {
		await collab.stop(); // stores what is pending before it exits
		process.exit(0);
	});
}
