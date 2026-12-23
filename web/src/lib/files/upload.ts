// Putting files on a work item or a page the way the server asks: the bytes go straight to the bucket, then the server is told.
// No browser or API client in this file, so it can be tested with a mock.
export type FileInfo = { id: string; name: string; size: number; type: string; url: string; embedded: boolean; createdBy?: string };
export type Grant = { id: string; upload: { url: string; method: string; headers: Record<string, string> } };
export interface FileApi {
	max: number; // the number of files the owner may hold
	list(): Promise<FileInfo[]>;
	request(file: File, embed: boolean): Promise<Grant>;
	complete(id: string): Promise<FileInfo>;
	remove(id: string): Promise<void>;
	open(id: string): Promise<string>; // an address that downloads the file
}

export const MAX_BYTES = 25 * 1024 * 1024;
export const CONCURRENCY = 3;
export type Reason = 'size' | 'count' | 'off' | 'error';
export type Failure = { file: File; reason: Reason };
export type Result = { done: FileInfo[]; failed: Failure[] };

// Uploads `files` (the order of the answer is the order given) at most `concurrency` at a time. One that fails does not stop the others.
export async function uploadFiles(
	api: Pick<FileApi, 'request' | 'complete'>,
	files: File[],
	o: { embed: boolean; room: number; concurrency?: number; put?: typeof fetch; onstate?: (file: File, state: 'start' | 'done' | 'failed') => void }
): Promise<Result> {
	const put = o.put ?? ((...args: Parameters<typeof fetch>) => fetch(...args));
	const failed: Failure[] = [];
	const accepted: { file: File; at: number }[] = [];
	files.forEach((file, at) => {
		if (file.size > MAX_BYTES) failed.push({ file, reason: 'size' });
		else if (accepted.length >= o.room) failed.push({ file, reason: 'count' });
		else accepted.push({ file, at });
	});
	const done: (FileInfo | undefined)[] = [];
	let next = 0;
	async function worker() {
		for (let job = accepted[next++]; job; job = accepted[next++]) {
			o.onstate?.(job.file, 'start');
			try {
				const grant = await api.request(job.file, o.embed);
				const res = await put(grant.upload.url, { method: grant.upload.method, headers: grant.upload.headers, body: job.file });
				if (!res.ok) throw new Error('upload');
				done[job.at] = await api.complete(grant.id);
				o.onstate?.(job.file, 'done');
			} catch (e) {
				failed.push({ file: job.file, reason: (e as { status?: number })?.status === 503 ? 'off' : 'error' });
				o.onstate?.(job.file, 'failed');
			}
		}
	}
	await Promise.all(Array.from({ length: Math.min(o.concurrency ?? CONCURRENCY, accepted.length) }, worker));
	return { done: done.filter((x): x is FileInfo => !!x), failed };
}
