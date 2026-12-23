// @ts-nocheck -- runs under node:test, and this project carries no node typings
import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import { colourOrFallback, contrast, FALLBACK, textOn } from './color.ts';

describe('text on a state colour', () => {
	it('is white on dark colours and dark on light ones', () => {
		assert.equal(textOn('#1e3a8a'), '#ffffff');
		assert.equal(textOn('#f59e0b'), '#000000'); // amber: white would give 2.1
		assert.equal(textOn('#000000'), '#ffffff');
		assert.equal(textOn('#ffffff'), '#000000');
	});
	it('always reaches 4.5:1 whatever the colour', () => {
		for (let r = 0; r < 256; r += 51) for (let g = 0; g < 256; g += 51) for (let b = 0; b < 256; b += 51) {
			const bg = '#' + [r, g, b].map((v) => v.toString(16).padStart(2, '0')).join('');
			assert.ok(contrast(bg, textOn(bg)) >= 4.5, `${bg} on ${textOn(bg)}`);
		}
	});
	it('reads short hex and rejects nonsense', () => {
		assert.equal(colourOrFallback('#fff'), '#fff');
		assert.equal(colourOrFallback('f59e0b'), '#f59e0b');
		assert.equal(colourOrFallback(''), FALLBACK);
		assert.equal(colourOrFallback('red; background:url(x)'), FALLBACK); // never put free text into a style
		assert.equal(colourOrFallback(undefined), FALLBACK);
	});
});
