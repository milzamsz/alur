import { client, ok } from '#lib/api';
import type { components } from '#lib/api/schema';
import type { FileApi, FileInfo } from './upload';

type Attachment = components['schemas']['Attachment'];
type PageFile = components['schemas']['PageFile'];

// Where files live: on a work item (attachments) or on a page (page files). Both answer the same shape here.
export type Target = { kind: 'item'; ws: string; ref: string; seq: number } | { kind: 'page'; ws: string; id: string };
export const targetKey = (t: Target) => (t.kind === 'item' ? `item/${t.ws}/${t.ref}/${t.seq}` : `page/${t.ws}/${t.id}`);

const itemContent = (t: { ws: string; ref: string; seq: number }, id: string) => `/api/v2/workspaces/${encodeURIComponent(t.ws)}/projects/${encodeURIComponent(t.ref)}/work-items/${t.seq}/attachments/${id}/content`;
const fromAttachment = (t: { ws: string; ref: string; seq: number }, a: Attachment): FileInfo => ({ id: a.id, name: a.filename, size: a.size, type: a.content_type, url: itemContent(t, a.id), embedded: a.embedded, createdBy: a.created_by });
const fromPageFile = (f: PageFile): FileInfo => ({ id: f.id, name: f.filename, size: f.size, type: f.content_type, url: f.url, embedded: f.embedded });

export function fileApi(t: Target): FileApi {
	if (t.kind === 'page') {
		const path = { ws: t.ws, id: t.id };
		return {
			max: 100,
			list: async () => (await ok(client.GET('/api/v2/workspaces/{ws}/pages/{id}/files', { params: { path } }))).items.map(fromPageFile),
			request: async (file, embed) => {
				const g = await ok(client.POST('/api/v2/workspaces/{ws}/pages/{id}/files', { params: { path }, body: { filename: file.name, content_type: file.type || 'application/octet-stream', size: file.size, ...(embed ? { embed } : {}) } }));
				return { id: g.file.id, upload: g.upload };
			},
			complete: async (id) => fromPageFile(await ok(client.POST('/api/v2/workspaces/{ws}/pages/{id}/files/{file}/complete', { params: { path: { ...path, file: id } } }))),
			remove: async (id) => void (await ok(client.DELETE('/api/v2/workspaces/{ws}/pages/{id}/files/{file}', { params: { path: { ...path, file: id } } }))),
			open: async (id) => `/api/v2/workspaces/${encodeURIComponent(t.ws)}/pages/${encodeURIComponent(t.id)}/files/${id}/content`
		};
	}
	const path = { ws: t.ws, ref: t.ref, seq: t.seq };
	return {
		max: 50,
		list: async () => (await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/attachments', { params: { path } }))).items.map((a) => fromAttachment(t, a)),
		request: async (file, embed) => {
			const g = await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/attachments', { params: { path }, body: { filename: file.name, content_type: file.type || 'application/octet-stream', size: file.size, ...(embed ? { embed } : {}) } }));
			return { id: g.attachment.id, upload: g.upload };
		},
		complete: async (id) => fromAttachment(t, await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/attachments/{id}/complete', { params: { path: { ...path, id } } }))),
		remove: async (id) => void (await ok(client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/attachments/{id}', { params: { path: { ...path, id } } }))),
		open: async (id) => (await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/attachments/{id}', { params: { path: { ...path, id } } }))).url
	};
}
