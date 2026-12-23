import type { components } from './api/schema';

export type Draft = components['schemas']['Draft'];

// What the Create work item modal is doing: closed, or open for a new item, or open on a draft being finished.
export const newItem = $state<{ open: boolean; project: string; draft: Draft | null }>({ open: false, project: '', draft: null });

export function openNewItem(project = '', draft: Draft | null = null) {
	newItem.project = project;
	newItem.draft = draft;
	newItem.open = true;
}

// The project last used, per workspace, so the modal opens on the one a person is working in.
const key = (slug: string) => `alur.lastProject.${slug}`;
export function lastProject(slug: string): string {
	try {
		return localStorage.getItem(key(slug)) ?? '';
	} catch {
		return '';
	}
}
export function rememberProject(slug: string, identifier: string) {
	try {
		localStorage.setItem(key(slug), identifier);
	} catch {
		/* not kept */
	}
}
