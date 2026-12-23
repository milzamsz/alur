// @ts-nocheck -- runs under node:test, and this project carries no node typings
import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import { initials } from './people.ts';

describe('initials', () => {
	it('takes the first letters of the first two words', () => {
		assert.equal(initials('Ada Lovelace'), 'AL');
		assert.equal(initials('Ada King Lovelace'), 'AK');
	});
	it('takes two letters of a single word', () => assert.equal(initials('ada'), 'AD'));
	it('uses the part of an address before the @', () => {
		assert.equal(initials('bob@example.com'), 'BO');
		assert.equal(initials('ada.lovelace@example.com'), 'AL');
	});
	it('does not fail on nothing', () => assert.equal(initials('  '), '?'));
});
