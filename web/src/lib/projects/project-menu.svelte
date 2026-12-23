<script lang="ts">
	import { goto } from '$app/navigation';
	import { toast } from 'svelte-sonner';
	import { m } from '#lib/paraglide/messages.js';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { confirmDialog } from '#lib/confirm.svelte';
	import { loadProjects } from '#lib/workspace.svelte';
	import { favorites, isFavorite, toggleFavorite } from '#lib/favorites.svelte';
	import type { Project } from '#lib/types';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu';
	import EllipsisIcon from '@lucide/svelte/icons/ellipsis';
	import SettingsIcon from '@lucide/svelte/icons/settings';
	import LinkIcon from '@lucide/svelte/icons/link-2';
	import StarIcon from '@lucide/svelte/icons/star';
	import ShareIcon from '@lucide/svelte/icons/share-2';
	import ArchiveIcon from '@lucide/svelte/icons/archive';
	import TrashIcon from '@lucide/svelte/icons/trash-2';
	import LogOutIcon from '@lucide/svelte/icons/circle-minus';

	// The options of one project, the same wherever its name is listed: the sidebar and the projects page.
	let { slug, project, class: triggerClass = '', align = 'end' }: { slug: string; project: Project; class?: string; align?: 'start' | 'end' } = $props();

	const at = (tail: string) => `/app/${slug}/projects/${project.identifier}${tail}`;
	// Only a project's admins can publish it, and the page for that is its settings.
	const canAdmin = $derived(project.role === 'admin');

	async function copyLink() {
		try {
			await navigator.clipboard.writeText(`${location.origin}${at('/work-items')}`);
			toast.success(m.pm2_link_copied());
		} catch {
			toast.error(m.pm2_error());
		}
	}
	async function archive() {
		if (!(await confirmDialog({ title: m.pm2_confirm_archive({ name: project.name }), action: m.confirm_archive() }))) return;
		try {
			await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/archive', { params: { path: { ws: slug, ref: project.identifier } } }));
			await loadProjects(slug);
			if (location.pathname.startsWith(at(''))) goto(`/app/${slug}/projects`);
		} catch (err) {
			toast.error(errorText(err, m.pm2_error()));
		}
	}
	async function leave() {
		if (!(await confirmDialog({ title: m.pm2_confirm_leave({ name: project.name }), action: m.confirm_leave() }))) return;
		try {
			await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/leave', { params: { path: { ws: slug, ref: project.identifier } } }));
			toast.success(m.pm2_left());
			await loadProjects(slug);
		} catch (err) {
			toast.error(errorText(err, m.pm2_leave_error()));
		}
	}
</script>

<DropdownMenu.Root>
	<DropdownMenu.Trigger class={triggerClass} aria-label={m.pm2_menu({ name: project.name })} data-testid="project-menu"><EllipsisIcon class="size-4" /></DropdownMenu.Trigger>
	<DropdownMenu.Content {align} class="w-52">
		<DropdownMenu.Item onclick={() => goto(at('/settings'))}><SettingsIcon class="size-4" /> {m.pm2_settings()}</DropdownMenu.Item>
		<DropdownMenu.Item onclick={copyLink}><LinkIcon class="size-4" /> {m.pm2_copy_link()}</DropdownMenu.Item>
		<DropdownMenu.Item onclick={() => toggleFavorite(slug, 'project', project.id)}><StarIcon class="size-4" /> {favorites.items && isFavorite('project', project.id) ? m.pm2_unstar() : m.pm2_star()}</DropdownMenu.Item>
		{#if canAdmin}<DropdownMenu.Item onclick={() => goto(at('/settings#publish'))}><ShareIcon class="size-4" /> {m.pm2_publish()}</DropdownMenu.Item>{/if}
		<DropdownMenu.Item onclick={() => goto(at('/archive'))}><ArchiveIcon class="size-4" /> {m.pm2_archives()}</DropdownMenu.Item>
		<DropdownMenu.Item onclick={() => goto(at('/archive'))}><TrashIcon class="size-4" /> {m.pm2_trash()}</DropdownMenu.Item>
		<DropdownMenu.Separator />
		<DropdownMenu.Item onclick={archive}><ArchiveIcon class="size-4" /> {m.pm2_archive()}</DropdownMenu.Item>
		{#if project.role}<DropdownMenu.Item class="text-destructive" onclick={leave}><LogOutIcon class="size-4" /> {m.pm2_leave()}</DropdownMenu.Item>{/if}
	</DropdownMenu.Content>
</DropdownMenu.Root>
