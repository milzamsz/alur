import { z } from 'zod';
import { m } from '#lib/paraglide/messages.js';
import { parseDollars } from '#lib/money.ts';

// Zod would try to compile its checks with new Function() and fall back when that is refused. The app's content
// security policy forbids it, so say so up front instead of having every page report a violation.
z.config({ jitless: true });

// The shape of each form, with its messages. They are functions so that the words are the ones of the language
// that is on when the form is submitted.

const required = () => m.field_required();

export const signIn = () => z.object({ email: z.string().trim().min(1, required()).pipe(z.email(m.auth_invalid_email())) });

export const newWorkspace = () =>
	z.object({
		name: z.string().trim().min(1, required()).max(80, m.field_max({ max: 80 })),
		slug: z.string().regex(/^[a-z0-9][a-z0-9-]{1,38}$/, m.val_slug())
	});

export const newProject = () =>
	z.object({
		name: z.string().trim().min(1, required()).max(120, m.field_max({ max: 120 })),
		identifier: z
			.string()
			.trim()
			.regex(/^[A-Za-z0-9]{1,10}$/, m.val_code())
			.transform((s) => s.toUpperCase()),
		visibility: z.enum(['public', 'private'])
	});

export const invite = () =>
	z
		.object({
			email: z.string().trim().min(1, required()).pipe(z.email(m.auth_invalid_email())),
			role: z.enum(['member', 'admin', 'guest']),
			projectRef: z.string(),
			projectRole: z.enum(['viewer', 'commenter', 'editor', 'member', 'admin'])
		})
		.superRefine((v, ctx) => {
			if (v.role === 'guest' && !v.projectRef) ctx.addIssue({ code: 'custom', path: ['projectRef'], message: m.val_guest_project() });
		});

// The amount is typed as dollars and cents and leaves as whole cents; a third decimal is refused, not rounded.
export const contribution = (minimumCentsPerMonth: number, formatMinimum: (cents: number) => string) =>
	z
		.object({ amount: z.string(), months: z.number().int().min(1).max(24) })
		.superRefine((v, ctx) => {
			const cents = parseDollars(v.amount);
			if (cents === null) ctx.addIssue({ code: 'custom', path: ['amount'], message: m.billing_error_amount() });
			else if (cents < v.months * minimumCentsPerMonth) ctx.addIssue({ code: 'custom', path: ['amount'], message: m.billing_error_minimum({ minimum: formatMinimum(minimumCentsPerMonth) }) });
		})
		.transform((v) => ({ cents: parseDollars(v.amount) as number, months: v.months }));

export const saveView = () =>
	z.object({
		name: z.string().trim().min(1, required()).max(80, m.field_max({ max: 80 })),
		visibility: z.enum(['shared', 'private'])
	});


export const newCycle = () =>
	z
		.object({ name: z.string().trim().min(1, required()).max(120, m.field_max({ max: 120 })), start_date: z.string(), end_date: z.string() })
		.superRefine((v, ctx) => {
			if (!!v.start_date !== !!v.end_date) ctx.addIssue({ code: 'custom', path: [v.start_date ? 'end_date' : 'start_date'], message: m.val_dates_both() });
			else if (v.start_date && v.end_date < v.start_date) ctx.addIssue({ code: 'custom', path: ['end_date'], message: m.val_dates_order() });
		});

export const newModule = () => z.object({ name: z.string().trim().min(1, required()).max(120, m.field_max({ max: 120 })) });

export const projectGeneral = () =>
	z.object({
		name: z.string().trim().min(1, required()).max(120, m.field_max({ max: 120 })),
		description: z.string().max(20000, m.field_max({ max: 20000 }))
	});

export const projectCode = () =>
	z.object({
		identifier: z
			.string()
			.trim()
			.regex(/^[A-Za-z0-9]{1,10}$/, m.val_code())
			.transform((s) => s.toUpperCase())
	});

export const newState = () =>
	z.object({
		name: z.string().trim().min(1, required()).max(60, m.field_max({ max: 60 })),
		group: z.enum(['backlog', 'unstarted', 'started', 'completed', 'cancelled']),
		color: z.string().regex(/^#[0-9a-fA-F]{6}$/, m.val_color())
	});

export const newPage = () => z.object({ title: z.string().trim().min(1, required()).max(200, m.field_max({ max: 200 })) });

// Costs are typed as dollars and cents and leave as whole cents.
export const costs = () =>
	z
		.object({ infra: z.string(), people: z.string(), support: z.string() })
		.superRefine((v, ctx) => {
			for (const k of ['infra', 'people', 'support'] as const) if (parseDollars(v[k]) === null) ctx.addIssue({ code: 'custom', path: [k], message: m.val_cost() });
		})
		.transform((v) => ({ infra: parseDollars(v.infra) as number, people: parseDollars(v.people) as number, support: parseDollars(v.support) as number }));
