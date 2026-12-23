import { client, ok } from '#lib/api';

// What a question may carry: images and PDFs, up to 10 MB each, four at a time (the server checks all of it again).
export const attachTypes = ['image/png', 'image/jpeg', 'image/gif', 'image/webp', 'application/pdf'];
export const maxAttachBytes = 10 << 20;
export const maxAttachFiles = 4;

export type Attached = { id: string; name: string; type: string; size: number };

// Puts a file where the server asks, straight into the bucket, then tells the server it is there.
export async function attachFile(ws: string, file: File): Promise<Attached> {
	const grant = await ok(client.POST('/api/v2/workspaces/{ws}/ai/attachments', { params: { path: { ws } }, body: { filename: file.name, content_type: file.type, size: file.size } }));
	const put = await fetch(grant.upload.url, { method: grant.upload.method, headers: grant.upload.headers, body: file });
	if (!put.ok) throw new Error('upload');
	const done = await ok(client.POST('/api/v2/workspaces/{ws}/ai/attachments/{id}/complete', { params: { path: { ws, id: grant.attachment.id } } }));
	return { id: done.id, name: done.filename, type: done.content_type, size: done.size };
}

export const kindOf = (f: File) => (attachTypes.includes(f.type) ? (f.size > maxAttachBytes ? 'big' : 'ok') : 'type');
