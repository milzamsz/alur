<script lang="ts">
	import * as AlertDialog from '#lib/components/ui/alert-dialog';
	import { confirmState, answerConfirm } from '#lib/confirm.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import TriangleAlertIcon from '@lucide/svelte/icons/triangle-alert';

	// The one confirmation dialog of the app. A dismissal by Escape, a click outside or Cancel answers no.
	const request = $derived(confirmState.request);
</script>

<AlertDialog.Root open={!!request} onOpenChange={(open) => !open && answerConfirm(false)}>
	<AlertDialog.Content data-testid="confirm-dialog">
		<AlertDialog.Header>
			{#if request?.danger !== false}
				<AlertDialog.Media class="bg-destructive/10 text-destructive"><TriangleAlertIcon aria-hidden="true" /></AlertDialog.Media>
			{/if}
			<AlertDialog.Title>{request?.title ?? ''}</AlertDialog.Title>
			{#if request?.description}<AlertDialog.Description>{request.description}</AlertDialog.Description>{/if}
		</AlertDialog.Header>
		<AlertDialog.Footer>
			<AlertDialog.Cancel onclick={() => answerConfirm(false)}>{m.cw_cancel()}</AlertDialog.Cancel>
			<AlertDialog.Action variant={request?.danger === false ? 'default' : 'destructive'} onclick={() => answerConfirm(true)} data-testid="confirm-ok">{request?.action ?? ''}</AlertDialog.Action>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
