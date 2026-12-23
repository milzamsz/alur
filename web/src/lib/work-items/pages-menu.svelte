<script lang="ts">
	import { goto } from '$app/navigation';
	import { toast } from 'svelte-sonner';
	import { m } from '#lib/paraglide/messages.js';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu';
	import * as Dialog from '#lib/components/ui/dialog';
	import FileTextIcon from '@lucide/svelte/icons/file-text';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import LinkIcon from '@lucide/svelte/icons/link-2';
	import ItemPages from './item-pages.svelte';

	// The pages linked to a work item, as a small button with their number (like the notes button of a CRM card): a menu
	// to make a page for the item, to link one that exists, or to see (and unlink) the ones it has.
	let { slug, project, item, class: className = '', canEdit = true }: { slug: string; project: string; item: { identifier: string; sequence: number; title: string; page_count?: number }; class?: string; canEdit?: boolean } = $props();

	let bump = $state(0);
	const count = $derived(Math.max(0, (item.page_count ?? 0) + bump));
	let viewing = $state(false);
	let linking = $state(false);
	const path = $derived({ ws: slug, ref: project, seq: item.sequence });

	async function create() {
		try {
			const p = await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/pages', { params: { path: { ws: slug, ref: project } }, body: { title: item.title } }));
			await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/pages', { params: { path }, body: { page_id: p.id } }));
			bump += 1;
			toast.success(m.pg_created());
			goto(`/app/${slug}/projects/${project}/pages?page=${p.id}`);
		} catch (e) {
			toast.error(errorText(e, m.pg_error()));
		}
	}
	function open(link: boolean) {
		linking = link;
		viewing = true;
	}
</script>

<DropdownMenu.Root>
	<DropdownMenu.Trigger aria-label={m.pg_icon({ id: item.identifier }) + (count > 0 ? ': ' + count : '')} title={m.pg_icon({ id: item.identifier })} data-testid="item-pages" class="flex h-6 items-center gap-1 rounded-md border px-1.5 text-xs text-muted-foreground hover:bg-accent {className}">
		<FileTextIcon class="size-3.5" aria-hidden="true" />{#if count > 0}<span class="text-foreground">{count}</span>{/if}
	</DropdownMenu.Trigger>
	<DropdownMenu.Content align="start" class="w-48">
		{#if canEdit}<DropdownMenu.Item onclick={create}><PlusIcon class="size-4" aria-hidden="true" /> {m.pg_create()}</DropdownMenu.Item>{/if}
		{#if canEdit}<DropdownMenu.Item onclick={() => open(true)}><LinkIcon class="size-4" aria-hidden="true" /> {m.wip_link_existing()}</DropdownMenu.Item>{/if}
		<DropdownMenu.Item onclick={() => open(false)}><FileTextIcon class="size-4" aria-hidden="true" /> {m.pg_view()}</DropdownMenu.Item>
	</DropdownMenu.Content>
</DropdownMenu.Root>

<Dialog.Root bind:open={viewing}>
	<Dialog.Content class="max-w-md">
		<Dialog.Header><Dialog.Title>{m.pg_title({ id: item.identifier })}</Dialog.Title></Dialog.Header>
		{#if viewing}
			<ItemPages {slug} ref={project} seq={item.sequence} {canEdit} autofocus={linking} changed={(n) => (bump = n - (item.page_count ?? 0))} />
		{/if}
	</Dialog.Content>
</Dialog.Root>
