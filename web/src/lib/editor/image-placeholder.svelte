<script lang="ts">
	import ImageIcon from '@lucide/svelte/icons/image';
	import * as Popover from '#lib/components/ui/popover';
	import * as Tabs from '#lib/components/ui/tabs';
	import { Button } from '#lib/components/ui/button';
	import { m } from '#lib/paraglide/messages.js';

	let { onfile, onlink, oncancel, open = $bindable(false), disabled = false }: {
		onfile: (file: File) => Promise<boolean>;
		onlink?: (url: string) => boolean;
		oncancel?: () => void;
		open?: boolean;
		disabled?: boolean;
	} = $props();
	let fileInput = $state<HTMLInputElement>();
	let url = $state('');
	let busy = $state(false);
	let invalid = $state(false);
	let dragging = $state(false);
	async function upload(file: File | undefined) {
		if (!file || busy || disabled) return;
		invalid = !file.type.startsWith('image/');
		if (invalid) { open = true; return; }
		busy = true;
		try { if (await onfile(file)) open = false; } finally { busy = false; }
	}
	function dragover(event: DragEvent) {
		if (!event.dataTransfer?.types.includes('Files')) return;
		event.preventDefault();
		if (!busy && !disabled) dragging = true;
	}
	function drop(event: DragEvent) {
		if (!event.dataTransfer?.files.length) return;
		event.preventDefault();
		event.stopPropagation();
		dragging = false;
		void upload(event.dataTransfer.files[0]);
	}

</script>

{#snippet uploadArea()}
	<button type="button" disabled={busy || disabled} class={['flex min-h-24 w-full flex-col items-center justify-center gap-2 rounded-md border border-dashed px-3 py-4 text-sm hover:bg-accent focus-visible:outline-2 focus-visible:outline-ring', dragging ? 'border-ring bg-accent' : 'bg-muted/40']} onclick={() => fileInput?.click()}
		ondragover={dragover} ondragleave={() => (dragging = false)} ondrop={drop}>
		<ImageIcon class="size-5" aria-hidden="true" />
		{busy ? m.editor_image_uploading() : m.editor_image_drop()}
	</button>
	{#if invalid}<p class="mt-2 text-sm text-destructive" role="alert">{m.editor_image_invalid()}</p>{/if}
{/snippet}

<Popover.Root bind:open onOpenChange={(next) => { open = next; if (!next) invalid = false; }}>
	<Popover.Trigger type="button" {disabled} class={['my-2 flex min-h-12 w-full items-center gap-2 rounded-lg border border-dashed px-4 text-start text-sm text-muted-foreground hover:border-muted-foreground hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring', dragging ? 'border-ring bg-accent' : 'bg-muted/40']}
		ondragover={dragover} ondragleave={() => (dragging = false)} ondrop={drop}>
		<ImageIcon class="size-4 shrink-0" aria-hidden="true" /> {m.editor_insert_image()}
	</Popover.Trigger>
	<Popover.Content role="dialog" align="start" class="w-72 max-w-[calc(100vw-2rem)]" aria-label={m.editor_insert_image()}>

		{#if onlink}
			<Tabs.Root value="file" onValueChange={() => (invalid = false)} class="gap-2" aria-busy={busy}>
				<Tabs.List aria-label={m.editor_insert_image()}>
					<Tabs.Trigger value="file" disabled={busy}>{m.editor_image_file()}</Tabs.Trigger>
					<Tabs.Trigger value="link" disabled={busy}>{m.tb_link()}</Tabs.Trigger>
				</Tabs.List>
				<Tabs.Content value="link">
					<form class="grid gap-2" onsubmit={(event) => {
						event.preventDefault();
						invalid = !onlink?.(url.trim());
					}}>
						<input type="text" inputmode="url" class="w-full rounded-md border bg-background px-2 py-1.5 text-sm" aria-label={m.sl_link_url()} placeholder={m.sl_link_url()} aria-invalid={invalid} oninput={() => (invalid = false)} bind:value={url} />
						{#if invalid}<p class="text-sm text-destructive" role="alert">{m.editor_image_local_url()}</p>{/if}
						<Button size="sm" type="submit" disabled={!url.trim()}>{m.editor_insert_image()}</Button>
					</form>
				</Tabs.Content>
				<Tabs.Content value="file">{@render uploadArea()}</Tabs.Content>
			</Tabs.Root>
		{:else}
			{@render uploadArea()}
		{/if}
		<input bind:this={fileInput} type="file" accept="image/*" class="hidden" aria-label={m.editor_image_choose()} onchange={async (event) => {
			const input = event.currentTarget;
			const file = input.files?.[0];
			input.value = '';
			await upload(file);
		}} />
		<Button size="xs" type="button" variant="ghost" class="self-end" disabled={busy} onclick={() => { open = false; oncancel?.(); }}>{m.cw_cancel()}</Button>
	</Popover.Content>
</Popover.Root>
