// @ts-nocheck -- runs under node:test, and this project carries no node typings
import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import { reactionEmoji, reactionNames, toggled } from './reactions.ts';

describe('toggled', () => {
	it('adds a new reaction last, as mine', () => {
		assert.deepEqual(toggled([{ emoji: 'heart', count: 2, mine: false }], 'rocket'), [
			{ emoji: 'heart', count: 2, mine: false },
			{ emoji: 'rocket', count: 1, mine: true }
		]);
	});
	it('joins a reaction others left', () => {
		assert.deepEqual(toggled([{ emoji: 'heart', count: 2, mine: false }], 'heart'), [{ emoji: 'heart', count: 3, mine: true }]);
	});
	it('takes mine back, and drops a reaction nobody has left', () => {
		assert.deepEqual(toggled([{ emoji: 'heart', count: 3, mine: true }], 'heart'), [{ emoji: 'heart', count: 2, mine: false }]);
		assert.deepEqual(toggled([{ emoji: 'heart', count: 1, mine: true }], 'heart'), []);
	});
	it('does not change what it was given', () => {
		const before = [{ emoji: 'heart', count: 1, mine: true }];
		toggled(before, 'heart');
		assert.deepEqual(before, [{ emoji: 'heart', count: 1, mine: true }]);
	});
	it('knows an emoji for every name', () => {
		for (const n of reactionNames) assert.ok(reactionEmoji[n]);
		assert.equal(reactionNames.length, 8);
	});
});
