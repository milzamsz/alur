import { m } from '#lib/paraglide/messages.js';

// What is wrong with a field is told by the server as a stable code, and the words are ours, in the person's language.
// The English phrase beside it is only read when an older server sends no code.
export type Detail = { code: string; limit?: number };

export function fieldText(detail: string, coded?: Detail): string {
	if (coded) {
		switch (coded.code) {
			case 'taken':
				return m.field_taken();
			case 'required':
				return m.field_required();
			case 'required_max':
				return m.field_required_max({ max: String(coded.limit ?? '') });
			case 'too_long':
				return m.field_max({ max: String(coded.limit ?? '') });
			default:
				return m.field_invalid();
		}
	}
	if (detail === 'taken') return m.field_taken();
	if (detail === 'required') return m.field_required();
	let x = /^required, at most (\d+) characters$/.exec(detail);
	if (x) return m.field_required_max({ max: x[1] });
	x = /^at most (\d+) characters$/.exec(detail);
	if (x) return m.field_max({ max: x[1] });
	return m.field_invalid();
}
