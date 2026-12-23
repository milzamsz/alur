import type { components, paths } from './api/schema';

export type ProjectChanges = NonNullable<paths['/api/v2/workspaces/{ws}/projects/{ref}']['patch']['requestBody']>['content']['application/json'];
export type StateInput = components['schemas']['StateInput'];
export type WorkItemUpdate = components['schemas']['WorkItemUpdate'];
export type InvitationInput = components['schemas']['InvitationInput'];
export type ProjectGrant = components['schemas']['ProjectGrant'];
export type ConsentInfo = components['schemas']['ConsentInfo'];
export type Approval = components['schemas']['Approval'];

// Shapes that the API contract (api/openapi.yaml) describes come from the generated schema,
// so a contract change that the web app does not follow fails `pnpm check`.
export type Me = components['schemas']['Me'];
export type Workspace = components['schemas']['WorkspaceSummary'];
export type Project = components['schemas']['Project'];
export type State = components['schemas']['State'];
export type WorkItem = components['schemas']['WorkItem'];
export const priorities = ['urgent', 'high', 'medium', 'low', 'none'] as const;
export type Notification = components['schemas']['Notification'];
export type Member = components['schemas']['Member'];
export type Invitation = components['schemas']['Invitation'];
export type StateRow = components['schemas']['State'];
export const stateGroups = ['backlog', 'unstarted', 'started', 'completed', 'cancelled'] as const;
export const featureNames = ['views', 'pages', 'cycles', 'modules', 'milestones', 'intake', 'time'] as const;
export type PageSummary = components['schemas']['PageSummary'];
export type PageFull = components['schemas']['Page'];
export type PageVersion = components['schemas']['PageVersion'];
export type Cycle = components['schemas']['Cycle'];
export type Module = components['schemas']['Module'];
export const moduleStatuses = ['backlog', 'planned', 'in_progress', 'paused', 'completed', 'cancelled'] as const;
