import { m } from '#lib/paraglide/messages.js';
import type { WorkItem } from './types';
import { getLocale } from '#lib/paraglide/runtime.js';

// Getters, so the label is written in the language that is on when it is read.
export const priorityLabel: Record<WorkItem['priority'], string> = {
	get urgent() {
		return m.priority_urgent();
	},
	get high() {
		return m.priority_high();
	},
	get medium() {
		return m.priority_medium();
	},
	get low() {
		return m.priority_low();
	},
	get none() {
		return m.priority_none();
	}
};

// Colours are limited to priority and state; everything else stays neutral.
export const priorityClass: Record<WorkItem['priority'], string> = {
	urgent: 'text-red-700 dark:text-red-400',
	high: 'text-orange-700 dark:text-orange-400',
	medium: 'text-amber-700 dark:text-amber-400',
	low: 'text-sky-700 dark:text-sky-400',
	none: 'text-muted-foreground'
};

export function formatDate(d: string | null): string {
	if (!d) return '';
	return new Intl.DateTimeFormat(getLocale(), { month: 'short', day: 'numeric', year: 'numeric' }).format(new Date(d + 'T00:00:00'));
}

export const isOverdue = (item: WorkItem) =>
	!!item.due_date && !item.completed && new Date(item.due_date + 'T23:59:59') < new Date();
