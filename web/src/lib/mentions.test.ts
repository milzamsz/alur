// @ts-nocheck -- runs under node:test, and this project carries no node typings
import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import { markMentions, pieces, suggest, typing } from './mentions.ts';

describe('mentions', () => {
	it('splits a comment around the people it names', () => {
		assert.deepEqual(pieces('hi @ada@example.com, look'), [
			{ text: 'hi ', mention: false },
			{ text: '@ada@example.com', mention: true },
			{ text: ', look', mention: false }
		]);
	});
	it('leaves a plain address and plain text alone', () => {
		assert.deepEqual(pieces('write to ada@example.com'), [{ text: 'write to ada@example.com', mention: false }]);
		assert.deepEqual(pieces(''), []);
	});
	it('finds what is being typed right before the caret', () => {
		assert.deepEqual(typing('hi @ad', 6), { start: 3, query: 'ad' });
		assert.deepEqual(typing('@', 1), { start: 0, query: '' });
		assert.deepEqual(typing('hi @ada@example.com', 20), null); // already a whole address
		assert.deepEqual(typing('hi there', 8), null);
		assert.deepEqual(typing('a@b', 3), null); // an address, not a mention
		assert.deepEqual(typing('hi @ad there', 6), { start: 3, query: 'ad' }); // only what is before the caret
	});
	it('suggests people by address or by a word of the name', () => {
		const people = [
			{ user_id: '1', name: 'Ada Lovelace', email: 'ada@example.com' },
			{ user_id: '2', name: 'Bob Stone', email: 'bob@example.com' }
		];
		assert.deepEqual(suggest(people, 'bo').map((p) => p.user_id), ['2']);
		assert.deepEqual(suggest(people, 'lace').map((p) => p.user_id), []);
		assert.deepEqual(suggest(people, 'stone').map((p) => p.user_id), ['2']);
		assert.deepEqual(suggest(people, '').map((p) => p.user_id), ['1', '2']);
	});
	it('marks the mentions of rendered text, and only there', () => {
		assert.equal(markMentions('<p>hi @ada@example.com!</p>'), '<p>hi <span class="rounded bg-accent px-1 font-medium" data-mention>@ada@example.com</span>!</p>');
		assert.equal(markMentions('<p><code>@ada@example.com</code> <a href="x">@bob@example.com</a></p>'), '<p><code>@ada@example.com</code> <a href="x">@bob@example.com</a></p>');
		assert.equal(markMentions('<p>write to ada@example.com</p>'), '<p>write to ada@example.com</p>');
	});
});
