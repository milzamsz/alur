// @ts-nocheck -- runs under node:test, and this project carries no node typings
import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import { contribution, costs, invite, newCycle, newModule, newPage, newProject, newState, newWorkspace, projectCode, projectGeneral, saveView, signIn } from './schemas.ts';
import { fieldText } from './field-text.ts';

const bad = (schema, values) => Object.fromEntries(schema.safeParse(values).error?.issues.map((i) => [String(i.path[0]), i.message]) ?? []);

describe('form schemas', () => {
	it('sign-in wants a real email address, trimmed', () => {
		assert.ok(signIn().safeParse({ email: '  ada@example.com ' }).success);
		assert.equal(signIn().parse({ email: '  ada@example.com ' }).email, 'ada@example.com');
		for (const email of ['', '   ', 'ada', 'ada@', '@example.com', 'ada@example']) assert.ok(bad(signIn(), { email }).email, email);
		assert.equal(bad(signIn(), { email: '' }).email, 'Required.');
		assert.equal(bad(signIn(), { email: 'nope' }).email, 'Enter a valid email address.');
	});
	it('a workspace address is lowercase letters, digits and hyphens', () => {
		assert.ok(newWorkspace().safeParse({ name: 'Acme', slug: 'acme-inc' }).success);
		for (const slug of ['', 'a', '-acme', 'Acme', 'acme inc', 'a'.repeat(40), 'acme_inc']) assert.ok(bad(newWorkspace(), { name: 'Acme', slug }).slug, slug);
		assert.ok(bad(newWorkspace(), { name: '   ', slug: 'acme' }).name);
	});
	it('a project code is one to ten letters or digits', () => {
		assert.ok(newProject().safeParse({ name: 'App', identifier: 'APP1', visibility: 'public' }).success);
		for (const identifier of ['', 'A B', 'APP-1', 'ABCDEFGHIJK']) assert.ok(bad(newProject(), { name: 'App', identifier, visibility: 'public' }).identifier, identifier);
		assert.ok(bad(newProject(), { name: 'App', identifier: 'APP', visibility: 'secret' }).visibility);
		assert.equal(newProject().parse({ name: 'App', identifier: 'app1', visibility: 'public' }).identifier, 'APP1', 'codes are written in capitals');
	});
	it('a guest invitation names the project to share, a member one does not', () => {
		const base = { email: 'g@example.com', projectRole: 'viewer' };
		assert.ok(invite().safeParse({ ...base, role: 'member', projectRef: '' }).success);
		assert.ok(invite().safeParse({ ...base, role: 'guest', projectRef: 'APP' }).success);
		assert.ok(bad(invite(), { ...base, role: 'guest', projectRef: '' }).projectRef);
		assert.ok(bad(invite(), { ...base, email: 'x', role: 'member', projectRef: '' }).email);
	});
	it('a contribution becomes whole cents and never rounds', () => {
		const s = contribution(100, (c) => '$' + c / 100);
		assert.deepEqual(s.parse({ amount: '5.50', months: 1 }), { cents: 550, months: 1 });
		assert.deepEqual(s.parse({ amount: '$12', months: 3 }), { cents: 1200, months: 3 });
		assert.ok(bad(s, { amount: '5.005', months: 1 }).amount, 'a third decimal');
		assert.ok(bad(s, { amount: 'five', months: 1 }).amount);
		assert.ok(bad(s, { amount: '0.99', months: 1 }).amount, 'under the minimum');
		assert.ok(bad(s, { amount: '2.00', months: 3 }).amount, 'the minimum is per month');
		assert.ok(s.safeParse({ amount: '3.00', months: 3 }).success);
		assert.ok(bad(s, { amount: '5', months: 25 }).months);
	});
	it('a view needs a name of at most 80 characters', () => {
		assert.ok(saveView().safeParse({ name: 'Urgent', visibility: 'shared' }).success);
		assert.ok(bad(saveView(), { name: ' ', visibility: 'shared' }).name);
		assert.ok(bad(saveView(), { name: 'x'.repeat(81), visibility: 'shared' }).name);
	});
});

describe('the other forms', () => {
	it('a cycle has both dates or neither, in order', () => {
		assert.ok(newCycle().safeParse({ name: 'Sprint 1', start_date: '', end_date: '' }).success);
		assert.ok(newCycle().safeParse({ name: 'Sprint 1', start_date: '2026-01-01', end_date: '2026-01-14' }).success);
		assert.ok(bad(newCycle(), { name: 'S', start_date: '2026-01-01', end_date: '' }).end_date);
		assert.ok(bad(newCycle(), { name: 'S', start_date: '', end_date: '2026-01-14' }).start_date);
		assert.ok(bad(newCycle(), { name: 'S', start_date: '2026-02-01', end_date: '2026-01-14' }).end_date);
		assert.ok(bad(newCycle(), { name: ' ', start_date: '', end_date: '' }).name);
	});
	it('a module, a page and a project need a name', () => {
		assert.ok(bad(newModule(), { name: '' }).name);
		assert.ok(newModule().safeParse({ name: 'Auth' }).success);
		assert.ok(bad(newPage(), { title: '   ' }).title);
		assert.ok(bad(projectGeneral(), { name: '', description: '' }).name);
		assert.ok(projectGeneral().safeParse({ name: 'App', description: '' }).success);
	});
	it('a project code is capitals and a state has a six-digit colour', () => {
		assert.equal(projectCode().parse({ identifier: ' app2 ' }).identifier, 'APP2');
		assert.ok(bad(projectCode(), { identifier: 'no spaces' }).identifier);
		assert.ok(newState().safeParse({ name: 'Review', group: 'started', color: '#a1a1aa' }).success);
		for (const color of ['', 'red', '#fff', '#12345g']) assert.ok(bad(newState(), { name: 'Review', group: 'started', color }).color, color);
		assert.ok(bad(newState(), { name: 'Review', group: 'doing', color: '#a1a1aa' }).group);
	});
	it('costs become whole cents and refuse anything else', () => {
		assert.deepEqual(costs().parse({ infra: '200', people: '500.50', support: '0' }), { infra: 20000, people: 50050, support: 0 });
		assert.ok(bad(costs(), { infra: '1.234', people: '1', support: '1' }).infra);
		assert.ok(bad(costs(), { infra: '1', people: 'x', support: '1' }).people);
		assert.ok(bad(costs(), { infra: '1', people: '1', support: '-3' }).support);
	});
});

describe('what the server says about a field', () => {
	it('reads the common phrases and never shows the rest in English', () => {
		assert.equal(fieldText('taken'), 'Already taken.');
		assert.equal(fieldText('required'), 'Required.');
		assert.equal(fieldText('required, at most 80 characters'), 'Required, at most 80 characters.');
		assert.equal(fieldText('at most 200 characters'), 'At most 200 characters.');
		assert.equal(fieldText('use an identifier such as ALUR-12'), 'Not valid.');
		// the code decides, not the wording: a reworded message still reads the same
		assert.equal(fieldText('this address is already used', { code: 'taken' }), 'Already taken.');
		assert.equal(fieldText('too many characters', { code: 'required_max', limit: 80 }), 'Required, at most 80 characters.');
		assert.equal(fieldText('too many characters', { code: 'too_long', limit: 200 }), 'At most 200 characters.');
		assert.equal(fieldText('required', { code: 'invalid' }), 'Not valid.');
	});
});
