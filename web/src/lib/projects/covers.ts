// The pictures a project card can wear. The app draws them itself, so nothing is fetched and nothing leaves the page.
export const covers = ['leaf', 'stones', 'dusk', 'ocean', 'sand', 'rose', 'slate', 'forest'] as const;
export type Cover = (typeof covers)[number];

const paint: Record<Cover, string> = {
	leaf: 'radial-gradient(circle at 20% 30%, #0f766e 0, transparent 55%), radial-gradient(circle at 80% 70%, #14532d 0, transparent 60%), linear-gradient(135deg, #064e3b, #134e4a)',
	stones: 'radial-gradient(circle at 15% 40%, #94a3b8 0, transparent 40%), radial-gradient(circle at 55% 65%, #475569 0, transparent 38%), radial-gradient(circle at 85% 35%, #64748b 0, transparent 40%), linear-gradient(135deg, #334155, #1e293b)',
	dusk: 'radial-gradient(circle at 20% 80%, #0e7490 0, transparent 50%), radial-gradient(circle at 80% 30%, #be123c 0, transparent 55%), linear-gradient(135deg, #1e293b, #7f1d1d)',
	ocean: 'radial-gradient(circle at 25% 35%, #38bdf8 0, transparent 50%), radial-gradient(circle at 75% 75%, #1d4ed8 0, transparent 55%), linear-gradient(135deg, #0c4a6e, #1e3a8a)',
	sand: 'radial-gradient(circle at 25% 30%, #fde68a 0, transparent 50%), radial-gradient(circle at 80% 70%, #d6a45f 0, transparent 55%), linear-gradient(135deg, #b45309, #92400e)',
	rose: 'radial-gradient(circle at 30% 30%, #fda4af 0, transparent 50%), radial-gradient(circle at 75% 75%, #e11d48 0, transparent 55%), linear-gradient(135deg, #9f1239, #831843)',
	slate: 'radial-gradient(circle at 20% 60%, #cbd5e1 0, transparent 45%), radial-gradient(circle at 80% 30%, #94a3b8 0, transparent 50%), linear-gradient(135deg, #475569, #334155)',
	forest: 'radial-gradient(circle at 25% 70%, #4ade80 0, transparent 45%), radial-gradient(circle at 75% 30%, #15803d 0, transparent 55%), linear-gradient(135deg, #14532d, #052e16)'
};

// A project with no cover of its own gets one from its code, so it is the same one every time.
export function coverOf(p: { cover?: string; identifier: string }): Cover {
	if (p.cover && p.cover in paint) return p.cover as Cover;
	let h = 0;
	for (const c of p.identifier) h = (h * 31 + c.charCodeAt(0)) >>> 0;
	return covers[h % covers.length];
}

export const background = (c: Cover) => paint[c];
