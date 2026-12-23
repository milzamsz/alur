// @ts-nocheck -- runs under node:test, and this project carries no node typings
import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import { arrangeFavorites, layoutOf, moveThing, moveFolder, moveId, orderBy } from './favorites-model.ts';

const t = (id, folder_id = null, position = 0) => ({ kind: 'project', id, folder_id, position });
const f = (id, position = 0) => ({ id, name: id, position });

describe('favorites arrangement', () => {
	it('shows folders in order with their things, then the loose ones', () => {
		const a = arrangeFavorites([t('a', 'F', 1), t('b', 'F', 0), t('c', null, 0), t('d', 'gone', 1)], [f('G', 1), f('F', 0)]);
		assert.deepEqual(a.folders.map((x) => [x.id, x.items.map((i) => i.id)]), [['F', ['b', 'a']], ['G', []]]);
		assert.deepEqual(a.loose.map((i) => i.id), ['c', 'd']); // a thing in a folder that no longer exists is loose
	});
	it('moves a thing before another, into a folder, or to the end', () => {
		const l = layoutOf([t('a', null, 0), t('b', null, 1), t('c', 'F', 0)], [f('F')]);
		assert.deepEqual(moveThing(l, t('b'), { before: t('a') }).items.map((i) => i.id), ['c', 'b', 'a']);
		const into = moveThing(l, t('a'), { into: 'F' }).items;
		assert.deepEqual(into.map((i) => [i.id, i.folder_id]), [['c', 'F'], ['a', 'F'], ['b', null]]);
		const out = moveThing(l, t('c'), { into: null }).items;
		assert.deepEqual(out.map((i) => [i.id, i.folder_id]), [['a', null], ['b', null], ['c', null]]);
		const beside = moveThing(l, t('a'), { before: t('c') }).items;
		assert.equal(beside.find((i) => i.id === 'a').folder_id, 'F'); // dropped on a thing in a folder: it joins that folder
	});
	it('ignores a drop it cannot place', () => {
		const l = layoutOf([t('a')], []);
		assert.equal(moveThing(l, t('x'), { into: null }), l);
		assert.equal(moveThing(l, t('a'), { before: t('x') }), l);
	});
	it('moves a folder', () => {
		const l = { folders: ['A', 'B', 'C'], items: [] };
		assert.deepEqual(moveFolder(l, 'C', 'A').folders, ['C', 'A', 'B']);
		assert.deepEqual(moveFolder(l, 'A', null).folders, ['B', 'C', 'A']);
		assert.equal(moveFolder(l, 'Z', 'A'), l);
	});
	it('orders a list by the ids a person placed, the rest after', () => {
		const list = [{ id: 'a' }, { id: 'b' }, { id: 'c' }, { id: 'd' }];
		assert.deepEqual(orderBy(list, ['c', 'a']).map((x) => x.id), ['c', 'a', 'b', 'd']);
		assert.deepEqual(moveId(['a', 'b', 'c'], 'c', 'a'), ['c', 'a', 'b']);
		assert.deepEqual(moveId(['a', 'b', 'c'], 'a', null), ['b', 'c', 'a']);
	});
});
