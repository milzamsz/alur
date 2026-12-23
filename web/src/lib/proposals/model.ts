import type { components } from '#lib/api/schema';

export type Proposal = components['schemas']['Proposal'];
export type ProposalSummary = components['schemas']['ProposalSummary'];
export type OpView = components['schemas']['ProposalOpView'];

// The order the kinds are shown in, and how the operations of a proposal depend on each other. An operation depends on the
// earlier operation that creates the item or page it names; selecting it needs that one selected too.
export const kindOrder = ['create_work_item', 'update_work_item', 'add_relation', 'create_page', 'link_page', 'add_criteria'] as const;

type Dep = Pick<OpView, 'ref' | 'depends_on'>;

/** Every operation that needs `ref`, directly or through another, in the order of the proposal. */
export function dependentsOf(ops: Dep[], ref: string): string[] {
	const gone = new Set([ref]);
	const out: string[] = [];
	// Operations come after what they need, so one pass in order finds the whole chain.
	for (const op of ops) {
		if (!gone.has(op.ref) && op.depends_on.some((d) => gone.has(d))) {
			gone.add(op.ref);
			out.push(op.ref);
		}
	}
	return out;
}

/** The operations `ref` needs that are not selected. */
export function missingDeps(ops: Dep[], selected: Set<string>, ref: string): string[] {
	const op = ops.find((o) => o.ref === ref);
	return op ? op.depends_on.filter((d) => !selected.has(d)) : [];
}

/** The selection after `ref` is unchecked: it and everything that needs it are out. */
export function deselect(ops: Dep[], selected: Set<string>, ref: string): Set<string> {
	const next = new Set(selected);
	next.delete(ref);
	for (const d of dependentsOf(ops, ref)) next.delete(d);
	return next;
}

/** The selection after `ref` is checked; nothing changes while something it needs is not selected. */
export function select(ops: Dep[], selected: Set<string>, ref: string): Set<string> {
	if (missingDeps(ops, selected, ref).length > 0) return selected;
	return new Set(selected).add(ref);
}

/** What is selected to begin with: everything that can be applied, which leaves out stale operations and what needs them. */
export function initialSelection(ops: (Dep & { stale: boolean })[]): Set<string> {
	const out = new Set<string>();
	for (const op of ops) if (!op.stale && op.depends_on.every((d) => out.has(d))) out.add(op.ref);
	return out;
}

export type Impact = { items: number; updates: number; relations: number; pages: number; links: number; criteria: number };

/** What applying the selection would do, in counts. */
export function impact(ops: Pick<OpView, 'ref' | 'kind' | 'op'>[], selected: Set<string>): Impact {
	const n: Impact = { items: 0, updates: 0, relations: 0, pages: 0, links: 0, criteria: 0 };
	for (const o of ops) {
		if (!selected.has(o.ref)) continue;
		const op = o.op as { items?: string[]; acceptance_criteria?: string[]; work_item?: unknown };
		switch (o.kind) {
			case 'create_work_item':
				n.items++;
				n.criteria += op.acceptance_criteria?.length ?? 0;
				break;
			case 'update_work_item':
				n.updates++;
				break;
			case 'add_relation':
				n.relations++;
				break;
			case 'create_page':
				n.pages++;
				if (op.work_item) n.links++;
				break;
			case 'link_page':
				n.links++;
				break;
			case 'add_criteria':
				n.criteria += op.items?.length ?? 0;
				break;
		}
	}
	return n;
}
