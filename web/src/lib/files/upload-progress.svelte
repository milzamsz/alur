<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';

	// `live` is false where the same uploads are announced elsewhere (the Files list), so a screen reader hears each once.
	let { uploading, live = true }: { uploading: { key: number; name: string }[]; live?: boolean } = $props();
</script>

<ul class="space-y-0.5 text-xs text-muted-foreground" role={live ? 'status' : undefined} aria-live={live ? 'polite' : undefined} data-testid="upload-progress">
	{#each uploading as u (u.key)}<li class="truncate">{m.tb_uploading({ name: u.name })}</li>{/each}
</ul>
