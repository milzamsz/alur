// @ts-nocheck -- runs under node:test, and this project carries no node typings
import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

// The browser and the collaboration server read and write pages with the same schema file; this keeps the two copies equal.
describe('the page schema', () => {
	it('is the same file in the editor and in the collaboration server', () => {
		const web = readFileSync(new URL('./schema.mjs', import.meta.url), 'utf8');
		const collab = readFileSync(new URL('../../../../collab/src/schema.mjs', import.meta.url), 'utf8');
		assert.equal(web, collab);
	});
});
