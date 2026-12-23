import { toast } from 'svelte-sonner';
import { m } from '#lib/paraglide/messages.js';
import { errorText } from '#lib/errors';
import { fileApi, targetKey, type Target } from './api';
import { uploadFiles, type FileApi, type FileInfo, type Result } from './upload';

// The files of one work item or page, shared by everything on screen that shows them: the Files list, and the editors that
// draw links to them (a link whose file is not in the list is "File removed").
export class FileStore {
	items = $state<FileInfo[]>([]);
	loaded = $state(false);
	uploading = $state<{ key: number; name: string }[]>([]);
	off = $state(false); // the server has no storage for files
	readonly api: FileApi;
	private serial = 0;

	constructor(readonly target: Target) {
		this.api = fileApi(target);
	}

	async load() {
		try {
			this.items = await this.api.list();
			this.loaded = true;
		} catch (e) {
			toast.error(errorText(e));
		}
	}

	add(...files: FileInfo[]) {
		this.items = [...this.items.filter((f) => !files.some((x) => x.id === f.id)), ...files];
	}

	async remove(id: string) {
		await this.api.remove(id);
		this.items = this.items.filter((f) => f.id !== id);
	}

	// Uploads the files, shows one message for what failed and answers what was uploaded. `embed` is true for what an editor drops.
	async upload(files: File[], embed: boolean): Promise<FileInfo[]> {
		const keys = new Map<File, number>();
		const result = await uploadFiles(this.api, files, {
			embed,
			room: Math.max(0, this.api.max - this.items.length),
			onstate: (file, state) => {
				if (state === 'start') {
					keys.set(file, ++this.serial);
					this.uploading = [...this.uploading, { key: this.serial, name: file.name }];
				} else this.uploading = this.uploading.filter((u) => u.key !== keys.get(file));
			}
		});
		this.add(...result.done);
		this.report(result);
		return result.done;
	}

	private report({ failed }: Result) {
		if (failed.some((f) => f.reason === 'off')) this.off = true;
		const shown = new Set<string>();
		for (const { file, reason } of failed) {
			const text = reason === 'size' ? m.files_error_size({ name: file.name }) : reason === 'count' ? m.files_error_count({ max: this.api.max }) : reason === 'off' ? m.files_off() : m.files_error_upload_name({ name: file.name });
			if (!shown.has(text)) toast.error(text);
			shown.add(text);
		}
	}
}

const stores = new Map<string, FileStore>();
export function fileStore(target: Target): FileStore {
	const key = targetKey(target);
	let store = stores.get(key);
	if (!store) stores.set(key, (store = new FileStore(target)));
	return store;
}
