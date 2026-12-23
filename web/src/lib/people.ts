// Initials for a round avatar: the first letters of the first two words of a name, or of the part of an address
// before the @.
export function initials(name: string): string {
	const base = name.includes('@') ? name.split('@')[0].replace(/[._+-]+/g, ' ') : name;
	const words = base.trim().split(/\s+/).filter(Boolean);
	if (words.length === 0) return '?';
	const letters = words.length === 1 ? [...words[0]].slice(0, 2) : [[...words[0]][0], [...words[1]][0]];
	return letters.join('').toUpperCase();
}
