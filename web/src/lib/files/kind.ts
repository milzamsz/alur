// What the editor knows about a file from its name and its address. The server alone decides what is served inline;
// this only picks how a link is drawn: a picture, a player or a card.
export type FileKind = 'image' | 'video' | 'audio' | 'file';

// The same types the server serves inline (see the spec): raster images, mp4/webm video, mp3/mp4/ogg/wav/webm audio.
const RASTER = new Set(['png', 'jpg', 'jpeg', 'gif', 'webp']);
const VIDEO = new Set(['mp4', 'webm']);
const AUDIO = new Set(['mp3', 'm4a', 'ogg', 'oga', 'wav', 'weba']);

export function fileKind(name: string): FileKind {
	const ext = /\.([a-z0-9]+)\s*$/i.exec(name)?.[1].toLowerCase() ?? '';
	return RASTER.has(ext) ? 'image' : VIDEO.has(ext) ? 'video' : AUDIO.has(ext) ? 'audio' : 'file';
}

// A raster image is picked by what the browser says the file is, so that a photo called "x" is still a photo.
export const isRaster = (file: { name: string; type: string }) => ['image/png', 'image/jpeg', 'image/gif', 'image/webp'].includes(file.type) || (!file.type && fileKind(file.name) === 'image');

// The id in the content address of an uploaded file of a work item (.../attachments/{id}/content) or of a page (.../files/{id}/content).
const CONTENT = /^\/api\/v2\/workspaces\/[^/]+\/(?:projects\/[^/]+\/work-items\/\d+\/attachments|pages\/[^/]+\/files)\/([0-9a-f-]{36})\/content(?:[?#].*)?$/i;
export const fileId = (href: unknown): string | null => (typeof href === 'string' ? (CONTENT.exec(href)?.[1].toLowerCase() ?? null) : null);

// "Removed" is known when the list of files of the page or item is loaded and does not hold the id, or when the address answered an error.
export const isGone = (id: string, files: readonly { id: string }[] | undefined, broken: ReadonlySet<string> = new Set()) =>
	broken.has(id) || (files !== undefined && !files.some((file) => file.id.toLowerCase() === id));

export function formatSize(n: number): string {
	return n < 1024 ? `${n} B` : n < 1024 * 1024 ? `${(n / 1024).toFixed(1)} KB` : `${(n / 1024 / 1024).toFixed(1)} MB`;
}

// The text of a link in Markdown must not hold a bracket or a line break.
export const linkName = (name: string) => name.replace(/[\[\]\\\r\n]/g, ' ').trim() || 'file';
