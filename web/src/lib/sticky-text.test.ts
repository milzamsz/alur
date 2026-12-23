// @ts-nocheck -- runs under node:test, and this project carries no node typings
import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import { checklist, lines, spans, toggle, wrap } from './sticky-text.ts';

describe('sticky text', () => {
	it('shows bold and italic, and leaves snake_case and stray markers alone', () => {
		assert.deepEqual(spans('a **b** c _d_ e'), [{ text: 'a ' }, { text: 'b', bold: true }, { text: ' c ' }, { text: 'd', italic: true }, { text: ' e' }]);
		assert.deepEqual(spans('off_sale and snake_case_name'), [{ text: 'off_sale and snake_case_name' }]);
		assert.deepEqual(spans('2 ** 3 and a * b'), [{ text: '2 ** 3 and a * b' }]);
		assert.deepEqual(spans(''), []);
	});
	it('reads task lines, ticked or not, and plain lines', () => {
		assert.deepEqual(lines('- [ ] call Cy\n- [x] send it\nnote'), [
			{ index: 0, check: true, checked: false, text: 'call Cy' },
			{ index: 1, check: true, checked: true, text: 'send it' },
			{ index: 2, check: false, checked: false, text: 'note' }
		]);
		assert.equal(lines('- [X] big x')[0].checked, true);
		assert.equal(lines('- [] not a task')[0].check, false);
	});
	it('ticks and unticks exactly the line asked, and nothing else', () => {
		assert.equal(toggle('- [ ] a\n- [ ] b', 1), '- [ ] a\n- [x] b');
		assert.equal(toggle('- [x] a\n- [ ] b', 0), '- [ ] a\n- [ ] b');
		assert.equal(toggle('plain\n- [ ] b', 0), 'plain\n- [ ] b');
		assert.equal(toggle('a', 5), 'a');
	});
	it('wraps a selection in a marker and takes it off again', () => {
		assert.deepEqual(wrap('make it loud', 8, 12, '**'), { body: 'make it **loud**', start: 10, end: 14 });
		assert.deepEqual(wrap('make it **loud**', 8, 16, '**'), { body: 'make it loud', start: 8, end: 12 });
		assert.deepEqual(wrap('make it **loud**', 10, 14, '**'), { body: 'make it loud', start: 8, end: 12 });
		assert.deepEqual(wrap('x', 1, 1, '_'), { body: 'x__', start: 2, end: 2 });
	});
	it('turns the caret line into a task and back', () => {
		assert.deepEqual(checklist('one\ntwo', 5), { body: 'one\n- [ ] two', caret: 11 });
		assert.deepEqual(checklist('one\n- [ ] two', 11), { body: 'one\ntwo', caret: 5 });
		assert.deepEqual(checklist('', 0), { body: '- [ ] ', caret: 6 });
	});
});
