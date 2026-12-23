// @ts-nocheck -- runs under node:test, and this project carries no node typings
import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import { arrange, canHide, effective, move, orderOf } from './nav-model.ts';

describe('sidebar arrangement', () => {
	it('shows the default order when nothing was chosen', () => {
		assert.deepEqual(arrange('main', [], []), { shown: ['home', 'inbox', 'drafts', 'my-work', 'stickies', 'ask'], more: [] });
		// the workspace section starts short: the rest waits under More, and Members and Contribution live in Settings
		assert.deepEqual(arrange('workspace', [], []), { shown: ['projects', 'views', 'analytics', 'cycles', 'initiatives', 'teamspaces'], more: ['dashboards', 'customers', 'updates', 'members', 'contribution'] });
	});
	it('stops using the start once a person has arranged anything', () => {
		assert.deepEqual(effective([], []).hidden, ['dashboards', 'customers', 'updates', 'members', 'contribution']);
		assert.deepEqual(effective(['inbox'], []), { order: ['inbox'], hidden: [] });
		assert.deepEqual(effective([], ['inbox']), { order: [], hidden: ['inbox'] });
		assert.equal(arrange('workspace', ['projects'], []).shown.length, 11);
	});
	it('puts a hidden item under More, in its place', () => {
		assert.deepEqual(arrange('workspace', [], ['updates', 'members']), { shown: ['projects', 'views', 'analytics', 'dashboards', 'cycles', 'initiatives', 'teamspaces', 'customers', 'contribution'], more: ['updates', 'members'] });
	});
	it('never hides Home, even when asked', () => {
		assert.deepEqual(arrange('main', [], ['home', 'inbox']).shown, ['home', 'drafts', 'my-work', 'stickies', 'ask']);
		assert.equal(canHide('home'), false);
		assert.equal(canHide('inbox'), true);
	});
	it('follows a person\'s order and places a key they never placed after the placed ones', () => {
		assert.deepEqual(arrange('main', ['my-work', 'home'], []).shown, ['my-work', 'home', 'inbox', 'drafts', 'stickies', 'ask']);
	});
	it('ignores keys it does not know, so an old arrangement keeps working after the sidebar changes', () => {
		assert.deepEqual(arrange('main', ['gone', 'inbox'], ['also-gone']).shown, ['inbox', 'home', 'drafts', 'my-work', 'stickies', 'ask']);
	});
	it('moves an item one place within its section, and stops at the edges', () => {
		assert.deepEqual(arrange('main', move([], [], 'inbox', -1), []).shown, ['inbox', 'home', 'drafts', 'my-work', 'stickies', 'ask']);
		assert.deepEqual(arrange('main', move([], [], 'home', -1), []).shown, ['home', 'inbox', 'drafts', 'my-work', 'stickies', 'ask']);
		assert.deepEqual(arrange('main', move([], [], 'my-work', 1), []).shown, ['home', 'inbox', 'drafts', 'stickies', 'my-work', 'ask']);
	});
	it('keeps the other section as it was when one is moved', () => {
		const order = move(['members', 'projects'], [], 'inbox', 1);
		assert.deepEqual(arrange('workspace', order, []).shown.slice(0, 2), ['members', 'projects']);
		assert.deepEqual(arrange('main', order, []).shown, ['home', 'drafts', 'inbox', 'my-work', 'stickies', 'ask']);
	});
	it('saves a full order that reads back the same', () => {
		const order = orderOf(['inbox', 'home'], ['updates']);
		assert.deepEqual(arrange('main', order, ['updates']).shown, ['inbox', 'home', 'drafts', 'my-work', 'stickies', 'ask']);
		assert.deepEqual(arrange('workspace', order, ['updates']).more, ['updates']);
	});
});
