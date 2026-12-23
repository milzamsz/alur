// Money is a whole number of US cents everywhere: never a float, so 0.1 + 0.2 cannot happen.

// parseDollars reads what a person typed ("5", "5.5", "5.50", "$5") as cents, or null when it is not an exact
// amount of dollars and cents.
export function parseDollars(input: string): number | null {
	const m = /^\$?\s*(\d{1,9})(?:\.(\d{1,2}))?$/.exec(input.trim());
	if (!m) return null;
	return Number(m[1]) * 100 + Number((m[2] ?? '').padEnd(2, '0') || 0);
}

// formatDollars writes cents as US dollars the way the locale writes numbers: $1,234.50 in English, US$1.234,50 in
// Indonesian. The amount is still whole cents; only the writing changes.
export function formatDollars(cents: number, locale = 'en'): string {
	const formatted = new Intl.NumberFormat(locale, { style: 'currency', currency: 'USD' }).format(Math.abs(cents) / 100);
	return cents < 0 ? '-' + formatted : formatted;
}
