// The client for the v2 API. `client` is typed from the generated contract (api/openapi.yaml):
// a wrong path, parameter or body fails `pnpm check`. Wrap a call in `ok(...)` to get the data
// back, or an ApiError with the envelope's code, message and per-field messages.
import createClient from 'openapi-fetch';
import type { paths } from './api/schema';

export const client = createClient<paths>({ baseUrl: '', credentials: 'same-origin' });

// Anti-forgery: the session cookie is attached by the browser on its own, so a request that
// changes data must also carry this session's token (from GET /api/v2/me) in a header.
let csrfToken = '';
export function setCsrfToken(token: string | undefined) {
	csrfToken = token ?? '';
}
client.use({
	onRequest({ request }) {
		if (csrfToken && !['GET', 'HEAD', 'OPTIONS'].includes(request.method)) request.headers.set('X-CSRF-Token', csrfToken);
		return request;
	}
});

type Result<T> = { data?: T; error?: unknown; response: Response };

export async function ok<T>(call: Promise<Result<T>>): Promise<T> {
	const { data, error, response } = await call;
	if (!response.ok) {
		const e = (error as { error?: { code?: string; message?: string; fields?: Record<string, string>; field_details?: Record<string, FieldDetail> } } | undefined)?.error;
		throw new ApiError(response.status, e?.code ?? 'internal', e?.message ?? response.statusText, e?.fields ?? {}, e?.field_details ?? {});
	}
	return data as T;
}

// What the server says is wrong with a field, as a stable code (see the contract).
export type FieldDetail = { code: string; limit?: number };

export class ApiError extends Error {
	constructor(
		public status: number,
		public code: string,
		message: string,
		public fields: Record<string, string> = {},
		public details: Record<string, FieldDetail> = {}
	) {
		super(message);
	}
}
