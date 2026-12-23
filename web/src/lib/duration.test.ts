// @ts-nocheck -- runs under node:test, and this project carries no node typings
import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import { formatDuration, parseDuration } from './duration.ts';

describe('parseDuration', () => {
	it('reads hours and minutes written several ways', () => {
		for (const [text, want] of [['1h 30m', 90], ['1h30m', 90], ['90m', 90], ['90', 90], ['1.5h', 90], ['1,5h', 90], ['2h', 120], ['45 min', 45], ['2 hours', 120], ['1:30', 90], ['0:45', 45], [' 3H ', 180], ['24h', 1440]]) {
			assert.equal(parseDuration(text), want, text);
		}
	});
	it('refuses what is not a duration, nothing, zero and more than a day', () => {
		for (const text of ['', '  ', 'soon', '0', '0m', '25h', '1441', '-5', '1h 90x', 'h', '1:75']) assert.equal(parseDuration(text), null, text);
	});
});

describe('formatDuration', () => {
	it('shows hours and minutes', () => {
		assert.equal(formatDuration(90), '1h 30m');
		assert.equal(formatDuration(45), '45m');
		assert.equal(formatDuration(120), '2h');
		assert.equal(formatDuration(1440), '24h');
		assert.equal(formatDuration(0), '0m');
	});
});
