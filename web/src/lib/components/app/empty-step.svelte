<script lang="ts">
	import { Button } from '#lib/components/ui/button';

	let { text, hint, label, href, onclick }: {
		text: string;
		hint?: string;
		label: string;
		href?: string;
		onclick?: () => void;
	} = $props();
</script>

<div class="flex flex-col items-center gap-3 px-4 py-8 text-center text-sm text-muted-foreground">
	<div>
		<p class="font-medium text-foreground">{text}</p>
		{#if hint}<p class="mt-1">{hint}</p>{/if}
	</div>
	<Button size="sm" variant="outline" {href} {onclick}>{label}</Button>
</div>
