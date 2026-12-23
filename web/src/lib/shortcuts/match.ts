import { shortcuts as all, type Action, type Shortcut } from './map.ts';

// What the matcher needs to know of a key press, so it can be tested without a browser.
export type Press = { key: string; mod: boolean; alt: boolean; shift: boolean; typing: boolean; dialog: boolean };

const SEQUENCE_MS = 1200; // how long the second key of a two-key shortcut may take

// Reads key presses one at a time and says which action, if any, each one completes. It holds the first key of a
// two-key shortcut until the second comes, or until too long passes.
export function createMatcher(list: Shortcut[] = all, now: () => number = Date.now) {
	let pending: { key: string; at: number } | null = null;
	return function press(p: Press): Action | null {
		const key = p.key.length === 1 ? p.key.toLowerCase() : p.key;
		// a chord with the platform key works while typing and with a dialog open: it is never a letter being typed
		if (p.mod) {
			pending = null;
			const hit = list.find((s) => s.action && s.keys.length === 1 && s.keys[0] === `mod+${key}`);
			return hit?.action ?? null;
		}
		if (p.alt || p.typing || p.dialog) {
			pending = null;
			return null;
		}
		if (pending && now() - pending.at <= SEQUENCE_MS) {
			const first = pending.key;
			pending = null;
			const hit = list.find((s) => s.action && s.keys.length === 2 && s.keys[0] === first && s.keys[1] === key);
			if (hit) return hit.action ?? null;
		}
		pending = null;
		if (list.some((s) => s.action && s.keys.length === 2 && s.keys[0] === key)) {
			pending = { key, at: now() };
			return null;
		}
		// "?" arrives as shift+/ on most keyboards: the shift is part of the character, not a modifier to refuse
		const hit = list.find((s) => s.action && s.keys.length === 1 && s.keys[0] === p.key);
		return hit?.action ?? null;
	};
}

// The keys of a shortcut as the person reads them: "mod" is Ctrl, or ⌘ on a Mac.
export function show(keys: string[], mac: boolean): string[] {
	return keys.map((k) => (k.startsWith('mod+') ? (mac ? '⌘' : 'Ctrl') + '+' + k.slice(4).toUpperCase() : k.length === 1 ? k.toUpperCase() : k));
}
