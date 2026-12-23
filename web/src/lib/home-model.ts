import { arrangeKeys, moveKey } from './nav-model.ts';

// The widgets of Home, in their default order. A person's arrangement (saved with their preferences) orders and
// hides them; the checklist only shows while there is something left to do, whatever the arrangement says.
export type WidgetKey = 'onboarding' | 'quicklinks' | 'recents' | 'stickies' | 'projects';
export const widgets: readonly WidgetKey[] = ['onboarding', 'quicklinks', 'recents', 'stickies', 'projects'];

export const arrangeWidgets = (order: string[], hidden: string[]) => arrangeKeys(widgets, order, hidden);
export const moveWidget = (order: string[], hidden: string[], key: WidgetKey, by: -1 | 1) => moveKey(widgets, order, hidden, key, by);
