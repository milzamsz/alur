// @ts-nocheck -- runs under node:test, and this project carries no node typings
import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import { createMatcher, show } from './match.ts';
import { shortcuts } from './map.ts';

const key = (k, extra = {}) => ({ key: k, mod: false, alt: false, shift: false, typing: false, dialog: false, ...extra });

describe('shortcuts', () => {
	it('does a one-key shortcut', () => {
		const press = createMatcher();
		assert.deepEqual(press(key('c')), { kind: 'create' });
		assert.deepEqual(press(key('[')), { kind: 'sidebar' });
		assert.deepEqual(press(key('?', { shift: true })), { kind: 'help' });
	});
	it('walks the rows of a list with j and k', () => {
		const press = createMatcher();
		assert.deepEqual(press(key('j')), { kind: 'row', by: 1 });
		assert.deepEqual(press(key('k')), { kind: 'row', by: -1 });
		assert.deepEqual(press(key('x')), { kind: 'pick' });
		assert.equal(press(key('x', { typing: true })), null);
		assert.equal(press(key('j', { typing: true })), null);
	});
	it('does a chord with the platform key, even while typing or with a dialog open', () => {
		const press = createMatcher();
		assert.deepEqual(press(key('k', { mod: true, typing: true })), { kind: 'palette' });
		assert.deepEqual(press(key('K', { mod: true, dialog: true })), { kind: 'palette' });
		assert.deepEqual(press(key('.', { mod: true })), { kind: 'assistant' });
		assert.equal(press(key('j', { mod: true })), null, 'a combination the browser owns is not taken');
	});
	it('goes to a place with g and then a letter', () => {
		const press = createMatcher();
		assert.equal(press(key('g')), null);
		assert.deepEqual(press(key('p')), { kind: 'go', to: '/projects' });
		assert.equal(press(key('g')), null);
		assert.deepEqual(press(key('h')), { kind: 'go', to: '' });
	});
	it('forgets the g when the second key is late, or is not a place', () => {
		let t = 0;
		const press = createMatcher(shortcuts, () => t);
		press(key('g'));
		t = 5000;
		assert.equal(press(key('p')), null, 'too late');
		press(key('g'));
		assert.equal(press(key('z')), null, 'no such place');
		assert.deepEqual(press(key('c')), { kind: 'create' }, 'and the key after it is itself again');
	});
	it('never types over a person: no letter works while typing, in a dialog, or with Alt', () => {
		const press = createMatcher();
		assert.equal(press(key('c', { typing: true })), null);
		assert.equal(press(key('c', { dialog: true })), null);
		assert.equal(press(key('c', { alt: true })), null);
		press(key('g'));
		assert.equal(press(key('p', { typing: true })), null, 'a g typed in a field starts nothing');
	});
	it('keeps no two shortcuts on the same keys, and none on a key the browser owns', () => {
		const seen = new Set();
		for (const s of shortcuts) {
			const id = s.keys.join(' ');
			assert.ok(!seen.has(id), `keys used twice: ${id}`);
			seen.add(id);
			assert.ok(!['mod+t', 'mod+w', 'mod+j', 'mod+n', 'mod+r', 'mod+l', 'mod+d', 'mod+p', 'mod+s'].includes(s.keys[0]), `the browser owns ${s.keys[0]}`);
		}
		assert.ok(shortcuts.filter((s) => s.keys.length === 2).every((s) => s.keys[0] === 'g'), 'a place is g and a letter');
	});
	it('shows the keys as a person reads them', () => {
		assert.deepEqual(show(['mod+k'], false), ['Ctrl+K']);
		assert.deepEqual(show(['mod+k'], true), ['⌘+K']);
		assert.deepEqual(show(['g', 'h'], false), ['G', 'H']);
		assert.deepEqual(show(['Escape'], false), ['Escape']);
	});
});
