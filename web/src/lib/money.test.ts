// @ts-nocheck -- runs under node:test, and this project carries no node typings
import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import { formatDollars, parseDollars } from './money.ts';

describe('money', () => {
	it('reads exact dollars and cents', () => {
		assert.equal(parseDollars('5'), 500);
		assert.equal(parseDollars('5.5'), 550);
		assert.equal(parseDollars('5.50'), 550);
		assert.equal(parseDollars('$12.05'), 1205);
		assert.equal(parseDollars(' 0.01 '), 1);
		assert.equal(parseDollars('0.10'), 10);
	});
	it('refuses anything that is not an exact amount', () => {
		for (const bad of ['', 'abc', '-1', '1.005', '1e3', '1,5', '.5', '5.', '1 000', '9999999999', '5.5.5']) assert.equal(parseDollars(bad), null, bad);
	});
	it('does not drift the way floats do', () => {
		assert.equal(parseDollars('0.1') + parseDollars('0.2'), parseDollars('0.3'));
		assert.equal(parseDollars('19.99'), 1999);
	});
	it('formats cents back', () => {
		assert.equal(formatDollars(1999), '$19.99');
		assert.equal(formatDollars(5), '$0.05');
		assert.equal(formatDollars(123456789), '$1,234,567.89');
		assert.equal(formatDollars(-250), '-$2.50');
		for (const c of [0, 1, 99, 100, 1999, 1000000]) assert.equal(parseDollars(formatDollars(c).replace(/,/g, '')), c);
		// Indonesian writes the separators the other way round and keeps the amount
		assert.equal(formatDollars(123456789, 'id').replace(/\s/g, ' '), 'US$1.234.567,89');
	});
});
