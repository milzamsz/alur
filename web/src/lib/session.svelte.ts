import { ApiError, client, ok, setCsrfToken } from './api';
import type { Me, Workspace } from './types';

// Who is signed in and which workspaces they belong to.
export const session = $state<{ me: Me | null; workspaces: Workspace[]; loaded: boolean }>({
	me: null,
	workspaces: [],
	loaded: false
});

export async function loadSession(): Promise<boolean> {
	try {
		session.me = await ok(client.GET('/api/v2/me'));
		setCsrfToken(session.me.csrf_token);
		session.workspaces = (await ok(client.GET('/api/v2/workspaces'))).items;
	} catch (e) {
		if (!(e instanceof ApiError && e.status === 401)) throw e;
		session.me = null;
		session.workspaces = [];
		setCsrfToken('');
	}
	session.loaded = true;
	return session.me !== null;
}
