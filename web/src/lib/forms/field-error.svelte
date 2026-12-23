<script lang="ts">
	// The message under a field. Its id is what the field's aria-describedby points at.
	let { name, error }: { name: string; error?: string } = $props();
</script>

{#if error}<p id="{name}-error" class="mt-1 text-sm text-destructive" data-testid="{name}-error">{error}</p>{/if}
