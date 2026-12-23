import { m } from '#lib/paraglide/messages.js';

// What a person can pick when asking an insight: the measures, the ways to slice, the kinds of chart.
export const measures = ['count', 'effort', 'cycle_time', 'lead_time', 'issue_age'] as const;
export const slices = ['state_group', 'state', 'priority', 'project', 'assignee', 'label', 'type', 'module', 'cycle', 'release', 'created_by', 'day', 'week', 'month'] as const;
export const segments = slices.filter((s) => !['day', 'week', 'month'].includes(s));
export const kinds = ['bar', 'line', 'donut', 'number'] as const;
export type Kind = (typeof kinds)[number];

export const measureLabel = (v: string) => ({ count: m.an_m_count(), effort: m.an_m_effort(), cycle_time: m.an_m_cycle_time(), lead_time: m.an_m_lead_time(), issue_age: m.an_m_issue_age() })[v] ?? v;
export const sliceLabel = (v: string) =>
	({ day: m.an_s_day(), week: m.an_s_week(), month: m.an_s_month(), state: m.an_s_state(), state_group: m.an_s_state_group(), priority: m.an_s_priority(), project: m.an_s_project(), assignee: m.an_s_assignee(), label: m.an_s_label(), type: m.an_s_type(), module: m.an_s_module(), cycle: m.an_s_cycle(), release: m.an_s_release(), created_by: m.an_s_created_by() })[v] ?? v;
export const kindLabel = (v: string) => ({ bar: m.an_k_bar(), line: m.an_k_line(), donut: m.an_k_donut(), number: m.an_k_number() })[v] ?? v;
