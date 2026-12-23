// @ts-nocheck -- runs under node:test, and this project carries no node typings
import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import { dependentsOf, deselect, impact, initialSelection, missingDeps, select } from './model.ts';

const op = (ref: string, kind: string, depends_on: string[] = [], extra = {}, stale = false) => ({ ref, kind, depends_on, stale, op: { ref, kind, ...extra } });
const ops = [
	op('meta', 'update_work_item'),
	op('offer', 'create_work_item', [], { acceptance_criteria: ['a'] }),
	op('sub', 'create_work_item', ['offer']),
	op('relate', 'add_relation', ['sub']),
	op('brief', 'create_page', [], { work_item: 'OG-2' }),
	op('crit', 'add_criteria', [], { items: ['x', 'y'] })
];

describe('proposal selection', () => {
	it('finds what needs an operation, through the chain', () => {
		assert.deepEqual(dependentsOf(ops, 'offer'), ['sub', 'relate']);
		assert.deepEqual(dependentsOf(ops, 'meta'), []);
	});
	it('unchecking an operation unchecks what needs it', () => {
		const all = new Set(ops.map((o) => o.ref));
		assert.deepEqual([...deselect(ops, all, 'offer')].sort(), ['brief', 'crit', 'meta']);
		assert.deepEqual([...deselect(ops, all, 'relate')].sort(), ['brief', 'crit', 'meta', 'offer', 'sub']);
	});
	it('does not check an operation whose need is not selected', () => {
		const some = new Set(['meta']);
		assert.deepEqual(missingDeps(ops, some, 'sub'), ['offer']);
		assert.equal(select(ops, some, 'sub').has('sub'), false);
		assert.equal(select(ops, new Set(['offer']), 'sub').has('sub'), true);
	});
	it('starts with everything that can be applied', () => {
		assert.equal(initialSelection(ops).size, 6);
		const stale = ops.map((o) => (o.ref === 'offer' ? { ...o, stale: true } : o));
		assert.deepEqual([...initialSelection(stale)].sort(), ['brief', 'crit', 'meta']);
	});
	it('counts what the selection would do', () => {
		assert.deepEqual(impact(ops, new Set(ops.map((o) => o.ref))), { items: 2, updates: 1, relations: 1, pages: 1, links: 1, criteria: 3 });
		assert.deepEqual(impact(ops, new Set(['crit'])), { items: 0, updates: 0, relations: 0, pages: 0, links: 0, criteria: 2 });
	});
});
