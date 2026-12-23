// The reactions a person can leave, in the order they are offered. The server knows them by name.
export const reactionEmoji: Record<string, string> = {
	thumbs_up: '👍',
	thumbs_down: '👎',
	smile: '😄',
	tada: '🎉',
	confused: '😕',
	heart: '❤️',
	rocket: '🚀',
	eyes: '👀'
};
export const reactionNames = Object.keys(reactionEmoji);

export type Reaction = { emoji: string; count: number; mine: boolean };

// The list after the caller adds or takes back one reaction, as the server will have it: a new reaction goes last,
// one nobody has left any more disappears.
export function toggled(list: Reaction[], name: string): Reaction[] {
	const found = list.find((r) => r.emoji === name);
	if (!found) return [...list, { emoji: name, count: 1, mine: true }];
	if (found.mine) return found.count <= 1 ? list.filter((r) => r !== found) : list.map((r) => (r === found ? { ...r, count: r.count - 1, mine: false } : r));
	return list.map((r) => (r === found ? { ...r, count: r.count + 1, mine: true } : r));
}
