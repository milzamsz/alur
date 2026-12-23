// Live updates: one event stream per open workspace. The stream says which kind of thing changed and never carries
// what it looks like, so every listener fetches again through the normal API, where permissions are checked.
// A listener that is told too often only loads once too often; one that is told too late shows what it showed.

export type LiveEvent = { type: string; project_id?: string; work_item_id?: string; page_id?: string; actor_id?: string };
type Listener = (e: LiveEvent) => void;

export const live = $state<{ connected: boolean }>({ connected: false });

const listeners = new Set<Listener>();
let source: EventSource | null = null;
let openSlug = '';

// The change types the server sends. A named event needs its own listener on an EventSource.
const types = [
	'project.created', 'project.updated', 'state.changed',
	'work_item.created', 'work_item.updated', 'comment.created', 'comment.updated', 'comment.deleted',
	'cycle.created', 'cycle.updated', 'module.created',
	'page.created', 'page.updated', 'page.deleted',
	'notification.created', 'contribution.paid', 'contribution.failed', 'contribution.refunded'
];

export function onLive(listener: Listener): () => void {
	listeners.add(listener);
	return () => listeners.delete(listener);
}

function tell(e: LiveEvent) {
	for (const l of listeners) {
		try {
			l(e);
		} catch {
			// one listener failing must not keep the others from hearing
		}
	}
}

// connectLive opens the stream of a workspace, or keeps the one that is open. The browser reconnects by itself
// and says where it stopped, so a short break loses nothing.
export function connectLive(slug: string) {
	if (source && openSlug === slug) return;
	disconnectLive();
	if (typeof EventSource === 'undefined') return;
	openSlug = slug;
	const es = new EventSource('/api/v2/workspaces/' + encodeURIComponent(slug) + '/events');
	source = es;
	es.addEventListener('hello', (m) => {
		live.connected = true;
		if (JSON.parse((m as MessageEvent).data).resync) tell({ type: 'resync' });
	});
	es.addEventListener('resync', () => tell({ type: 'resync' }));
	es.addEventListener('revoked', () => {
		disconnectLive();
		tell({ type: 'revoked' });
	});
	for (const t of types) es.addEventListener(t, (m) => tell(JSON.parse((m as MessageEvent).data)));
	es.onerror = () => {
		live.connected = false; // the browser tries again; a refused stream (signed out, not a member) stays closed
	};
}

export function disconnectLive() {
	source?.close();
	source = null;
	openSlug = '';
	live.connected = false;
}

// debounced makes a listener that runs once after a burst of events.
export function debounced(fn: () => void, ms = 300): () => void {
	let t: ReturnType<typeof setTimeout> | undefined;
	return () => {
		clearTimeout(t);
		t = setTimeout(fn, ms);
	};
}
