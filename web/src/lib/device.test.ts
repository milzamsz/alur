// @ts-nocheck -- runs under node:test, and this project carries no node typings
import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import { deviceName } from './device.ts';

describe('device names', () => {
	const cases: [string, string, string][] = [
		['Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36', 'Chrome', 'Mac'],
		['Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36 Edg/126.0.0.0', 'Edge', 'Windows'],
		['Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1', 'Safari', 'iPhone'],
		['Mozilla/5.0 (X11; Linux x86_64; rv:127.0) Gecko/20100101 Firefox/127.0', 'Firefox', 'Linux'],
		['Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Mobile Safari/537.36', 'Chrome', 'Android']
	];
	for (const [ua, browser, system] of cases) {
		it(`reads ${browser} on ${system}`, () => assert.deepEqual(deviceName(ua), { browser, system }));
	}
	it('says nothing it does not know', () => assert.deepEqual(deviceName(''), { browser: '', system: '' }));
	it('does not call Chrome on iPhone Safari, nor Edge Chrome', () => {
		assert.equal(deviceName('Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 CriOS/126.0 Mobile/15E148 Safari/604.1').browser, 'Chrome');
		assert.equal(deviceName('Chrome/126 Safari/537 Edg/126').browser, 'Edge');
	});
});
