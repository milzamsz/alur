// Asks the person to confirm an action in the app's own dialog, in place of the browser's confirm(). The dialog is
// drawn once by ConfirmHost in the root layout; confirmDialog() opens it and resolves with the answer.
type Request = { title: string; description?: string; action: string; danger: boolean; resolve: (ok: boolean) => void };

export const confirmState = $state<{ request: Request | null }>({ request: null });

export function confirmDialog(options: { title: string; description?: string; action: string; danger?: boolean }): Promise<boolean> {
	return new Promise((resolve) => {
		// A new question replaces one still open: that one is answered no.
		confirmState.request?.resolve(false);
		confirmState.request = { title: options.title, description: options.description, action: options.action, danger: options.danger ?? true, resolve };
	});
}

export function answerConfirm(ok: boolean) {
	const request = confirmState.request;
	confirmState.request = null;
	request?.resolve(ok);
}
