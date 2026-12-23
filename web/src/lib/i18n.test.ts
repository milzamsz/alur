// @ts-nocheck -- runs under node:test, and this project carries no node typings
import assert from 'node:assert/strict';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join } from 'node:path';
import { describe, it } from 'node:test';

// The two languages must say the same things: the same messages, taking the same values. A translation that
// forgets a placeholder shows "{count}" to a person, or drops a number they needed.
const load = (loc) => JSON.parse(readFileSync(new URL('../../messages/' + loc + '.json', import.meta.url), 'utf8'));
const en = load('en');
const id = load('id');
const keys = (o) => Object.keys(o).filter((k) => k !== '$schema');
const params = (s) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort();

function sources(dir, out = []) {
	for (const name of readdirSync(dir)) {
		const p = join(dir, name);
		if (name === 'paraglide') continue; // generated
		if (statSync(p).isDirectory()) sources(p, out);
		else if (/\.(svelte|ts)$/.test(name) && !name.endsWith('.test.ts')) out.push(p);
	}
	return out;
}

describe('translations', () => {
	it('have the same messages in both languages', () => {
		assert.deepEqual(keys(id).sort(), keys(en).sort());
	});
	it('take the same values in both languages', () => {
		for (const k of keys(en)) assert.deepEqual(params(id[k]), params(en[k]), k);
	});
	it('are never empty', () => {
		for (const k of keys(en)) {
			assert.ok(en[k].trim().length > 0, 'en ' + k);
			assert.ok(id[k].trim().length > 0, 'id ' + k);
		}
	});
	it('are all used, and every message the code calls exists', () => {
		const code = sources(new URL('./', import.meta.url).pathname.replace(/\/lib\/$/, '/')).map((p) => readFileSync(p, 'utf8')).join('\n');
		const used = new Set([...code.matchAll(/\bm\.(\w+)/g)].map((x) => x[1]));
		for (const k of keys(en)) assert.ok(used.has(k), 'unused message: ' + k);
		for (const u of used) assert.ok(u in en, 'the code calls a message that does not exist: ' + u);
	});
	it('are translated, not copied, where the languages differ', () => {
		const same = keys(en).filter((k) => en[k] === id[k] && /[a-z]{4,}/i.test(en[k]));
		// Names that read the same in both (Status, Intake, ID) are allowed; this list is the allowance.
		const allowed = new Set(['nav_intake', 'billing_status', 'wi_col_id', 'members_role_admin', 'members_option_admin', 'module_status_backlog', 'feature_intake', 'state_group_backlog', 'title_wiki', 'pg_wiki', 'set_agents_command', 'ms_items_placeholder', 'upd_in', 'home_now', 'links_url_placeholder', 'react_toggle', 'time_total', 'ini_status', 'an_s_label', 'wh_url_placeholder', 'nin_title', 'gh_title', 'gh_slack_title', 'wh_format', 'set_assistant', 'as_title', 'sl_g_media', 'sl_emoji', 'mdl_kind_anthropic', 'mdl_base_placeholder', 'mdl_model', 'mdl_model_placeholder', 'aiw_model', 'bd_mode', 'bd_autopilot', 'pj_filter', 'gen_logo']);
		const copied = same.filter((k) => !allowed.has(k));
		assert.deepEqual(copied, [], 'identical in both languages: add a translation or allow it here');
	});
});
