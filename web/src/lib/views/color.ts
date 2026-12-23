// A bar on the timeline takes the colour of its state, and states carry any colour a person picked. The text on it
// is white or black, whichever reads better: one of the two always reaches a contrast of 4.5:1.
const parse = (hex: string): [number, number, number] | null => {
	const m = /^#?([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(hex.trim());
	if (!m) return null;
	const h = m[1].length === 3 ? [...m[1]].map((c) => c + c).join('') : m[1];
	return [0, 2, 4].map((i) => parseInt(h.slice(i, i + 2), 16)) as [number, number, number];
};

const luminance = ([r, g, b]: [number, number, number]) => {
	const f = (v: number) => {
		const s = v / 255;
		return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
	};
	return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
};

export const contrast = (a: string, b: string): number => {
	const x = parse(a);
	const y = parse(b);
	if (!x || !y) return 1;
	const [hi, lo] = [luminance(x), luminance(y)].sort((p, q) => q - p);
	return (hi + 0.05) / (lo + 0.05);
};

export const FALLBACK = '#52525b';
export const textOn = (background: string): string => (contrast(background, '#ffffff') >= contrast(background, '#000000') ? '#ffffff' : '#000000');
export const colourOrFallback = (c: string | undefined): string => (c && parse(c) ? (c.startsWith('#') ? c : '#' + c) : FALLBACK);
