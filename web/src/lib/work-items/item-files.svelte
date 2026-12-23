<script lang="ts">
	import FilesPanel from '#lib/files/files-panel.svelte';

	let { slug, ref, seq, canEdit }: { slug: string; ref: string; seq: number; canEdit: boolean } = $props();
</script>

<FilesPanel target={{ kind: 'item', ws: slug, ref, seq }} {canEdit} own testid="item-files" />
