import { redirect } from '@sveltejs/kit';

// Typed by hand: this route has no +page.svelte, so SvelteKit generates no ./$types for it
// in a clean checkout and the automatic typing of `load` cannot work.
export function load({ params }: { params: { ws: string } }) {
	redirect(307, `/app/${params.ws}/settings/general`);
}
