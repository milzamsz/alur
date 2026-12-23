// @ts-nocheck -- runs under node:test, and this project carries no node typings
import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import { arrangeWidgets, moveWidget } from './home-model.ts';

describe('home widgets', () => {
	it('shows every widget in its default order when nothing was chosen', () => {
		assert.deepEqual(arrangeWidgets([], []), { shown: ['onboarding', 'quicklinks', 'recents', 'stickies', 'projects'], more: [] });
	});
	it('hides what was hidden and follows the chosen order', () => {
		assert.deepEqual(arrangeWidgets(['stickies', 'recents'], ['quicklinks']), { shown: ['stickies', 'recents', 'onboarding', 'projects'], more: ['quicklinks'] });
	});
	it('ignores keys it does not know', () => {
		assert.deepEqual(arrangeWidgets(['gone', 'projects'], ['also-gone']).shown, ['projects', 'onboarding', 'quicklinks', 'recents', 'stickies']);
	});
	it('moves a widget one place and stops at the edges', () => {
		assert.deepEqual(moveWidget([], [], 'recents', -1), ['onboarding', 'recents', 'quicklinks', 'stickies', 'projects']);
		assert.deepEqual(moveWidget([], [], 'onboarding', -1), ['onboarding', 'quicklinks', 'recents', 'stickies', 'projects']);
		assert.deepEqual(moveWidget([], [], 'projects', 1), ['onboarding', 'quicklinks', 'recents', 'stickies', 'projects']);
	});
	it('moves a hidden widget among the rest too', () => {
		// hidden ones list after the shown ones, so a hidden widget starts last and moves up from there
		assert.deepEqual(moveWidget([], ['recents'], 'recents', -1), ['onboarding', 'quicklinks', 'stickies', 'recents', 'projects']);
	});
});
