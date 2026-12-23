// @ts-nocheck -- runs under node:test, and this project carries no node typings
import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import { addDays, addMonths, barPlace, calendarDay, daysBetween, monthGrid, span, startOfWeek } from './dates.ts';

describe('calendar days', () => {
	it('adds days across month, year and leap days', () => {
		assert.equal(addDays('2026-12-31', 1), '2027-01-01');
		assert.equal(addDays('2028-02-28', 1), '2028-02-29');
		assert.equal(addDays('2027-02-28', 1), '2027-03-01');
		assert.equal(addDays('2026-03-01', -1), '2026-02-28');
	});
	it('counts days between, not hours, over a daylight-saving change', () => {
		assert.equal(daysBetween('2026-03-28', '2026-03-30'), 2);
		assert.equal(daysBetween('2026-10-24', '2026-10-26'), 2);
		assert.equal(daysBetween('2026-12-10', '2026-12-01'), -9);
	});
	it('starts the week on Monday', () => {
		assert.equal(startOfWeek('2026-11-29'), '2026-11-23'); // a Sunday
		assert.equal(startOfWeek('2026-11-23'), '2026-11-23'); // a Monday
		assert.equal(startOfWeek('2026-11-25'), '2026-11-23');
	});
	it('moves by months', () => {
		assert.equal(addMonths('2026-11-15', 1), '2026-12-01');
		assert.equal(addMonths('2026-12-15', 1), '2027-01-01');
		assert.equal(addMonths('2026-01-31', -1), '2025-12-01');
		assert.equal(addMonths('2026-03-10', -14), '2025-01-01');
	});
	it('lays a month out in whole weeks, Monday first', () => {
		const g = monthGrid('2026-11-10'); // 1 November 2026 is a Sunday
		assert.equal(g[0][0], '2026-10-26');
		assert.equal(g[0][6], '2026-11-01');
		assert.equal(g.at(-1)![6], '2026-12-06');
		assert.equal(g.every((w) => w.length === 7), true);
		assert.ok(g.flat().includes('2026-11-30'));
		assert.equal(monthGrid('2026-02-01').length, 5); // February 2026 starts on a Sunday and has 28 days
	});
	it('puts an item on its due day, else its start day', () => {
		assert.equal(calendarDay({ due_date: '2026-12-05', start_date: '2026-12-01' }), '2026-12-05');
		assert.equal(calendarDay({ due_date: null, start_date: '2026-12-01' }), '2026-12-01');
		assert.equal(calendarDay({ due_date: null, start_date: null }), null);
	});
	it('gives one date a one day span and no date no span', () => {
		assert.deepEqual(span({ due_date: '2026-12-05', start_date: null }), { from: '2026-12-05', to: '2026-12-05' });
		assert.deepEqual(span({ due_date: null, start_date: '2026-12-01' }), { from: '2026-12-01', to: '2026-12-01' });
		assert.equal(span({ due_date: null, start_date: null }), null);
	});
	it('places bars in a window and clips what sticks out', () => {
		assert.deepEqual(barPlace({ from: '2026-12-01', to: '2026-12-02' }, '2026-12-01', 10), { left: 0, width: 20, clippedStart: false, clippedEnd: false });
		assert.deepEqual(barPlace({ from: '2026-12-09', to: '2026-12-20' }, '2026-12-01', 10), { left: 80, width: 20, clippedStart: false, clippedEnd: true });
		assert.deepEqual(barPlace({ from: '2026-11-20', to: '2026-12-02' }, '2026-12-01', 10), { left: 0, width: 20, clippedStart: true, clippedEnd: false });
		assert.equal(barPlace({ from: '2026-11-01', to: '2026-11-30' }, '2026-12-01', 10), null);
		assert.equal(barPlace({ from: '2026-12-11', to: '2026-12-12' }, '2026-12-01', 10), null);
	});
});
