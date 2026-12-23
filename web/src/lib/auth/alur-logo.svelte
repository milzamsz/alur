<script lang="ts">
	// The alur.work wordmark, drawn the way the site draws it: "alur", a round dot in the brand color, "work", in Sora bold.
	let { class: className = '' }: { class?: string } = $props();
</script>

<span class="inline-flex items-baseline whitespace-nowrap font-[family-name:Sora,ui-sans-serif,system-ui,sans-serif] font-bold leading-none tracking-[-0.02em] text-foreground {className}" role="img" aria-label="alur.work">
	<span aria-hidden="true">alur</span><span class="mx-[0.08em] inline-block size-[0.3em] rounded-full bg-primary" aria-hidden="true"></span><span aria-hidden="true">work</span>
</span>
