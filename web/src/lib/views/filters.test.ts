// @ts-nocheck -- runs under node:test, and this project carries no node typings
import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import type { WorkItem } from '#lib/types';
import { matches, readFilters, sameFilters } from './filters.ts';

const item = (o: Partial<WorkItem>) => ({ id: 'i', identifier: 'APP-1', title: 'Crash on save', state_id: 's1', priority: 'high', cycle_id: null, assignee_ids: ['u1'], ...o }) as WorkItem;

describe('view filters', () => {
	it('reads only the filters the list understands', () => {
		assert.deepEqual(readFilters(new URLSearchParams('state=s1&layout=board&peek=3&q=crash&owner=x')), { state: 's1', q: 'crash' });
	});
	it('needs every filter to pass', () => {
		assert.equal(matches(item({}), { state: 's1', priority: 'high' }, 'u1'), true);
		assert.equal(matches(item({}), { state: 's1', priority: 'low' }, 'u1'), false);
		assert.equal(matches(item({}), { state: 's2' }, 'u1'), false);
	});
	it('resolves "me" to the signed-in person and rejects others', () => {
		assert.equal(matches(item({}), { assignee: 'me' }, 'u1'), true);
		assert.equal(matches(item({}), { assignee: 'me' }, 'u2'), false);
		assert.equal(matches(item({ assignee_ids: [] }), { assignee: 'me' }, 'u1'), false);
		assert.equal(matches(item({}), { assignee: 'u1' }, 'u9'), true);
	});
	it('searches title and key without regard to case', () => {
		assert.equal(matches(item({}), { q: 'CRASH' }, 'u'), true);
		assert.equal(matches(item({}), { q: 'app-1' }, 'u'), true);
		assert.equal(matches(item({}), { q: 'login' }, 'u'), false);
	});
	it('filters on the cycle', () => {
		assert.equal(matches(item({ cycle_id: 'c1' }), { cycle: 'c1' }, 'u'), true);
		assert.equal(matches(item({ cycle_id: null }), { cycle: 'c1' }, 'u'), false);
	});
	it('compares filter sets, treating an absent filter as empty', () => {
		assert.equal(sameFilters({ q: 'a' }, { q: 'a', state: '' }), true);
		assert.equal(sameFilters({ q: 'a' }, { q: 'b' }), false);
	});
});
