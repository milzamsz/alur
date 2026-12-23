import { m } from '#lib/paraglide/messages.js';
import { ApiError } from './api';

// What a person reads when a call fails. The server sends a stable code with every error; the words come from
// here, in the person's language. A code with no entry falls back to the sentence the screen gave for what it
// was doing ("Could not save the change"), and the server's own English is never shown.
const byCode: Record<string, () => string> = {
	unauthorized: m.err_unauthorized,
	forbidden: m.err_forbidden,
	not_found: m.err_not_found,
	conflict: m.err_conflict,
	validation_failed: m.err_validation,
	rate_limited: m.err_rate_limited,
	workspace_read_only: m.banner_read_only,
	insufficient_scope: m.err_scope,
	csrf_token_invalid: m.err_csrf,
	payment_unavailable: m.err_payment
};

export function errorText(e: unknown, fallback: string = m.common_something_wrong()): string {
	if (e instanceof ApiError) return byCode[e.code]?.() ?? fallback;
	if (e instanceof TypeError) return m.err_network(); // fetch could not reach the server
	return fallback;
}
