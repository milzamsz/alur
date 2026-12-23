<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { errorText } from '#lib/errors';
	import { client, ok } from '#lib/api';
	import * as Dialog from '#lib/components/ui/dialog';
	import { Button } from '#lib/components/ui/button';
	import { Input } from '#lib/components/ui/input';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import LinkIcon from '@lucide/svelte/icons/link';
	import XIcon from '@lucide/svelte/icons/x';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import type { components } from '#lib/api/schema';

	type Link = components['schemas']['QuickLink'];
	let { slug }: { slug: string } = $props();
	let links = $state<Link[]>([]);
	let loading = $state(true);
	let open = $state(false);
	let title = $state('');
	let url = $state('');
	let urlError = $state('');
	let busy = $state(false);

	async function load() {
		try {
			links = (await ok(client.GET('/api/v2/workspaces/{ws}/quick-links', { params: { path: { ws: slug } } }))).items;
		} catch (e) {
			toast.error(errorText(e, m.home_link_error_load()));
		} finally {
			loading = false;
		}
	}
	onMount(load);

	const host = (u: string) => {
		try {
			return new URL(u).hostname.replace(/^www\./, '');
		} catch {
			return u;
		}
	};
	async function add(e: Event) {
		e.preventDefault();
		urlError = '';
		let ok_ = false;
		try {
			const u = new URL(url.trim());
			ok_ = u.protocol === 'http:' || u.protocol === 'https:';
		} catch {
			ok_ = false;
		}
		if (!ok_) return (urlError = m.home_link_bad());
		busy = true;
		try {
			const made = await ok(client.POST('/api/v2/workspaces/{ws}/quick-links', { params: { path: { ws: slug } }, body: { title: title.trim(), url: url.trim() } }));
			links = [made, ...links];
			open = false;
			title = url = '';
		} catch (err) {
			toast.error(errorText(err, m.home_link_error()));
		} finally {
			busy = false;
		}
	}
	async function remove(l: Link) {
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/quick-links/{id}', { params: { path: { ws: slug, id: l.id } } }));
			links = links.filter((x) => x.id !== l.id);
		} catch (e) {
			toast.error(errorText(e, m.home_link_error_remove()));
		}
	}
</script>

<section aria-labelledby="hw-ql" data-testid="quicklinks">
	<div class="mb-3 flex items-center justify-between">
		<h2 id="hw-ql" class="text-sm font-medium">{m.hw_quicklinks()}</h2>
		<Button variant="outline" size="sm" onclick={() => ((open = true), (urlError = ''))}><PlusIcon class="size-3.5" /> {m.home_add_link()}</Button>
	</div>
	<div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
		{#each links as l (l.id)}
			<div class="group relative">
				<a href={l.url} target="_blank" rel="noopener noreferrer" class="flex items-center gap-3 rounded-lg border p-3 hover:bg-accent">
					<span class="grid size-8 shrink-0 place-items-center rounded bg-muted text-muted-foreground"><LinkIcon class="size-4" /></span>
					<span class="min-w-0"><span class="block truncate text-sm font-medium">{l.title}</span><span class="block truncate text-xs text-muted-foreground">{host(l.url)}</span></span>
				</a>
				<button class="absolute right-1.5 top-1.5 grid size-6 place-items-center rounded text-muted-foreground opacity-0 hover:bg-background focus:opacity-100 group-hover:opacity-100" aria-label={m.home_link_remove({ title: l.title })} onclick={() => remove(l)}><XIcon class="size-3.5" /></button>
			</div>
		{:else}
			{#if !loading}<p class="text-sm text-muted-foreground sm:col-span-2 lg:col-span-3">{m.home_link_none()}</p>{/if}
		{/each}
	</div>
</section>

<Dialog.Root bind:open>
	<Dialog.Content class="sm:max-w-md">
		<Dialog.Title>{m.home_add_link()}</Dialog.Title>
		<Dialog.Description class="sr-only">{m.home_add_link()}</Dialog.Description>
		<form class="space-y-3" onsubmit={add} novalidate>
			<Input aria-label={m.home_link_title()} placeholder={m.home_link_title()} bind:value={title} />
			<div>
				<Input type="url" aria-label={m.home_link_url()} placeholder="https://" aria-invalid={urlError ? 'true' : undefined} bind:value={url} />
				{#if urlError}<p class="mt-1 text-xs text-destructive" role="alert">{urlError}</p>{/if}
			</div>
			<div class="flex justify-end"><Button type="submit" disabled={busy} aria-busy={busy}>{m.home_link_save()}</Button></div>
		</form>
	</Dialog.Content>
</Dialog.Root>
