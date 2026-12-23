<script lang="ts">
	import XIcon from '@lucide/svelte/icons/x';
	import { toast } from 'svelte-sonner';
	import { m } from '#lib/paraglide/messages.js';
	import { errorText } from '#lib/errors';
	import { session } from '#lib/session.svelte';
	import { onLive } from '#lib/live.svelte';
	import DropZone from './drop-zone.svelte';
	import UploadProgress from './upload-progress.svelte';
	import { formatSize } from './kind';
	import { fileStore } from './store.svelte';
	import type { Target } from './api';
	import type { FileInfo } from './upload';

	// The Files area of a work item or a page: the list, upload (button or drop) and remove.
	// `own`: only the uploader may remove (work items); a page leaves the decision to the server.
	let { target, canEdit, own = false, testid = 'files' }: { target: Target; canEdit: boolean; own?: boolean; testid?: string } = $props();
	const store = $derived(fileStore(target));
	let input = $state<HTMLInputElement | null>(null);
	const busy = $derived(store.uploading.length > 0);

	$effect(() => {
		void store.load();
	});

	// a saved text (ours or somebody else's) can remove the files its links no longer point to
	$effect(() => onLive((e) => (e.type === 'page.updated' || e.type === 'work_item.updated' || e.type.startsWith('comment.')) && void store.load()));

	async function add(files: File[]) {
		await store.upload(files, false);
		if (input) input.value = '';
	}
	async function open(f: FileInfo) {
		try {
			window.location.assign(await store.api.open(f.id));
		} catch (e) {
			toast.error(errorText(e));
		}
	}
	async function remove(f: FileInfo) {
		try {
			await store.remove(f.id);
		} catch (e) {
			toast.error(errorText(e));
		}
	}
	const id = $derived(`${testid}-title`);
</script>

<DropZone ondrop={canEdit && !store.off ? add : undefined} disabled={!canEdit || store.off}>
	<section class="space-y-2" aria-labelledby={id} data-testid={testid}>
		<div class="flex items-center justify-between gap-2">
			<h3 {id} class="text-sm font-medium">{m.files_title({ count: store.items.length })}</h3>
			{#if !store.off && canEdit}
				<label class="inline-flex h-7 cursor-pointer items-center rounded-md border px-2.5 text-xs hover:bg-accent focus-within:outline-2 focus-within:outline-ring {busy ? 'pointer-events-none opacity-60' : ''}">
					{busy ? m.files_uploading() : m.files_add()}
					<input bind:this={input} type="file" multiple class="sr-only" disabled={busy} aria-label={m.files_add()} onchange={(e) => add(Array.from(e.currentTarget.files ?? []))} />
				</label>
			{/if}
		</div>
		<ul class="space-y-1">
			{#each store.items as f (f.id)}
				<li class="flex items-center gap-2 text-sm">
					<button class="min-w-0 flex-1 truncate text-left hover:underline" onclick={() => open(f)}>{f.name}</button>
					<span class="shrink-0 text-xs text-muted-foreground">{formatSize(f.size)}</span>
					{#if canEdit && (!own || f.createdBy === session.me?.id)}
						<button class="rounded px-1.5 text-xs text-muted-foreground hover:bg-accent" aria-label={m.files_remove({ name: f.name })} onclick={() => remove(f)}><XIcon class="size-3.5" aria-hidden="true" /></button>
					{/if}
				</li>
			{:else}
				<li class="text-xs text-muted-foreground">{m.files_none()}</li>
			{/each}
		</ul>
		<UploadProgress uploading={store.uploading} />
		{#if store.off}
			<p class="text-xs text-muted-foreground" role="status">{m.files_off()}</p>
		{/if}
	</section>
</DropZone>
