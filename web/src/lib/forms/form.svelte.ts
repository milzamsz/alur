import type { z } from 'zod';
import { ApiError } from '#lib/api';
import { errorText } from '#lib/errors';
import { fieldText } from './field-text.ts';

// One pattern for every form, so each of them behaves the same way:
//
//   - the schema (Zod) checks what the browser can know before anything is sent; the server stays the authority
//     and its per-field errors come back into the same places;
//   - every message is written in the person's language (the schema is a function, read at submit time);
//   - the first field with a problem takes focus, is marked aria-invalid and is described by its message;
//   - the submit button reads aria-busy while the request runs, and a second click does nothing.
//
// Give the form `novalidate` (the browser's own bubbles are neither translated nor announced the same way) and each
// input a `name` that is the key in the schema.

export type Errors = Record<string, string>;

export function createForm<S extends z.ZodType>(options: {
	schema: () => S;
	values: () => z.input<S>;
	submit: (values: z.output<S>) => Promise<void>;
	// What to say when the failure has no field to blame ("Could not save the change").
	fallback?: string;
}) {
	let errors = $state<Errors>({});
	let formError = $state('');
	let busy = $state(false);

	function focusFirst(form: HTMLFormElement | null, names: string[]) {
		for (const name of names) {
			const el = form?.querySelector<HTMLElement>('[name="' + CSS.escape(name) + '"]');
			if (el) return el.focus();
		}
	}

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		if (busy) return;
		const form = e.currentTarget instanceof HTMLFormElement ? e.currentTarget : null;
		errors = {};
		formError = '';
		const parsed = options.schema().safeParse(options.values());
		if (!parsed.success) {
			const found: Errors = {};
			for (const issue of parsed.error.issues) {
				const key = String(issue.path[0] ?? '');
				if (key && !(key in found)) found[key] = issue.message;
			}
			errors = found;
			focusFirst(form, Object.keys(found));
			return;
		}
		busy = true;
		try {
			await options.submit(parsed.data);
		} catch (err) {
			if (err instanceof ApiError && Object.keys(err.fields).length > 0) {
				errors = Object.fromEntries(Object.entries(err.fields).map(([k, v]) => [k, fieldText(v, err.details[k])]));
				formError = errorText(err, options.fallback);
				focusFirst(form, Object.keys(err.fields));
			} else {
				formError = errorText(err, options.fallback);
			}
		} finally {
			busy = false;
		}
	}

	return {
		get errors() {
			return errors;
		},
		get formError() {
			return formError;
		},
		get busy() {
			return busy;
		},
		submit,
		// Attributes for an input: its name, and the marks that tell a screen reader it is invalid and why.
		field(name: string) {
			const bad = errors[name];
			return { name, 'aria-invalid': bad ? ('true' as const) : undefined, 'aria-describedby': bad ? name + '-error' : undefined };
		},
		setError(name: string, message: string) {
			errors = { ...errors, [name]: message };
		},
		clear() {
			errors = {};
			formError = '';
		}
	};
}
