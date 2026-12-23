import { client, ok } from './api';
import type { components } from './api/schema';

export type Billing = components['schemas']['Billing'];

// Where the open workspace stands on its contribution, for the banner and the billing page.
export const billing = $state<{ slug: string; status: Billing | null }>({ slug: '', status: null });

export async function loadBilling(slug: string) {
	try {
		billing.status = await ok(client.GET('/api/v2/workspaces/{ws}/billing', { params: { path: { ws: slug } } }));
		billing.slug = slug;
	} catch {
		billing.status = null; // the banner is a courtesy; the page shows its own error
	}
}
