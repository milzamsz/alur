// The keyboard of the app, in one list: the handler reads it to know what a key does, and the help dialog reads it to show
// what the keys are, so the two cannot drift. The rules it follows, so a new shortcut can be judged against them:
//  - a key that types a letter works only when nobody is typing, and never while a dialog is open;
//  - a chord with the platform key (Ctrl on Windows and Linux, Command on a Mac) works anywhere, as ⌘K does;
//  - places are two keys, "g" and then a letter that names the place (g h: home), so a letter is spent once, on "g";
//  - nothing takes a combination the browser already owns (Ctrl+T, Ctrl+W, Ctrl+J, F5...);
//  - what a shortcut does, a button does too, and the help lists the shortcut beside it.
export type Action =
	| { kind: 'palette' }
	| { kind: 'help' }
	| { kind: 'sidebar' }
	| { kind: 'assistant' }
	| { kind: 'create' }
	| { kind: 'pick' } // pick or unpick the row in focus
	| { kind: 'row'; by: 1 | -1 } // the next or the previous row of the list on the page
	| { kind: 'go'; to: string }; // a path under the workspace: '' is its home

export type Group = 'general' | 'create' | 'go' | 'list' | 'editor';

export type Shortcut = {
	id: string;
	group: Group;
	keys: string[]; // the keys to press in order: ['g', 'h'] is g then h; ['mod+k'] is a chord
	action?: Action; // absent for keys the editor handles itself, which are listed for the help only
};

export const shortcuts: Shortcut[] = [
	{ id: 'palette', group: 'general', keys: ['mod+k'], action: { kind: 'palette' } },
	{ id: 'help', group: 'general', keys: ['?'], action: { kind: 'help' } },
	{ id: 'sidebar', group: 'general', keys: ['['], action: { kind: 'sidebar' } },
	{ id: 'assistant', group: 'general', keys: ['mod+.'], action: { kind: 'assistant' } },
	{ id: 'close', group: 'general', keys: ['Escape'] },
	{ id: 'create', group: 'create', keys: ['c'], action: { kind: 'create' } },
	{ id: 'go-home', group: 'go', keys: ['g', 'h'], action: { kind: 'go', to: '' } },
	{ id: 'go-inbox', group: 'go', keys: ['g', 'i'], action: { kind: 'go', to: '/inbox' } },
	{ id: 'go-drafts', group: 'go', keys: ['g', 'd'], action: { kind: 'go', to: '/drafts' } },
	{ id: 'go-work', group: 'go', keys: ['g', 'm'], action: { kind: 'go', to: '/my-work' } },
	{ id: 'go-projects', group: 'go', keys: ['g', 'p'], action: { kind: 'go', to: '/projects' } },
	{ id: 'go-views', group: 'go', keys: ['g', 'v'], action: { kind: 'go', to: '/views' } },
	{ id: 'go-cycles', group: 'go', keys: ['g', 'c'], action: { kind: 'go', to: '/cycles' } },
	{ id: 'go-analytics', group: 'go', keys: ['g', 'a'], action: { kind: 'go', to: '/analytics' } },
	{ id: 'go-wiki', group: 'go', keys: ['g', 'w'], action: { kind: 'go', to: '/wiki' } },
	{ id: 'go-stickies', group: 'go', keys: ['g', 's'], action: { kind: 'go', to: '/stickies' } },
	{ id: 'go-ask', group: 'go', keys: ['g', 'q'], action: { kind: 'go', to: '/ask' } },
	{ id: 'go-settings', group: 'go', keys: ['g', ','], action: { kind: 'go', to: '/settings/general' } },
	{ id: 'next-row', group: 'list', keys: ['j'], action: { kind: 'row', by: 1 } },
	{ id: 'prev-row', group: 'list', keys: ['k'], action: { kind: 'row', by: -1 } },
	{ id: 'pick-row', group: 'list', keys: ['x'], action: { kind: 'pick' } },
	{ id: 'open-row', group: 'list', keys: ['Enter'] },
	{ id: 'slash', group: 'editor', keys: ['/'] },
	{ id: 'bold', group: 'editor', keys: ['mod+b'] },
	{ id: 'italic', group: 'editor', keys: ['mod+i'] }
];
