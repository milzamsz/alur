<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { session } from '#lib/session.svelte';
	import { toast } from 'svelte-sonner';
	import type { components } from '#lib/api/schema';

	type Rules = components['schemas']['WorkspacePolicies'];
	const slug = $derived(page.params.ws ?? '');
	const me = $derived(session.workspaces.find((w) => w.slug === slug));
	const canManage = $derived(me?.role === 'owner' || me?.role === 'admin');
	let rules = $state<Rules>({ project_creation: 'members', member_invites: 'admins', public_intake: true, public_projects: false });
	let loaded = $state(false);
	let saving = $state(false);

	$effect(() => {
		void slug;
		ok(client.GET('/api/v2/workspaces/{ws}/policies', { params: { path: { ws: slug } } }))
			.then((r) => {
				rules = r;
				loaded = true;
			})
			.catch(() => (loaded = true));
	});
	async function save(e: Event) {
		e.preventDefault();
		saving = true;
		try {
			rules = await ok(client.PUT('/api/v2/workspaces/{ws}/policies', { params: { path: { ws: slug } }, body: rules }));
			toast.success(m.rules_saved());
		} catch (err) {
			toast.error(errorText(err, m.rules_error()));
		} finally {
			saving = false;
		}
	}
</script>

<svelte:head><title>{m.rules_title()}</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-2xl space-y-5 px-6 py-8">
		<div>
			<h1 class="text-sm font-medium">{m.rules_title()}</h1>
			<p class="mt-1 text-xs text-muted-foreground">{canManage ? m.rules_hint() : m.rules_read_only()}</p>
		</div>
		{#if loaded}
			<form class="space-y-4 text-sm" onsubmit={save}>
				<label class="flex flex-col gap-1"><span class="font-medium">{m.rules_projects()}</span>
					<select class="h-9 rounded-md border bg-background px-2" bind:value={rules.project_creation} disabled={!canManage}>
						<option value="members">{m.rules_who_members()}</option><option value="admins">{m.rules_who_admins()}</option>
					</select></label>
				<label class="flex flex-col gap-1"><span class="font-medium">{m.rules_invites()}</span>
					<select class="h-9 rounded-md border bg-background px-2" bind:value={rules.member_invites} disabled={!canManage}>
						<option value="admins">{m.rules_who_admins()}</option><option value="members">{m.rules_invite_members()}</option>
					</select></label>
				<label class="flex items-center gap-2"><input type="checkbox" bind:checked={rules.public_intake} disabled={!canManage} />{m.rules_public()}</label>
				<label class="flex items-start gap-2"><input class="mt-1" type="checkbox" bind:checked={rules.public_projects} disabled={!canManage} data-testid="rule-public-projects" /><span>{m.rules_public_projects()}<br /><span class="text-xs text-muted-foreground">{m.rules_public_projects_hint()}</span></span></label>
				{#if canManage}<button class="h-9 rounded-md bg-primary px-3 font-medium text-primary-foreground disabled:opacity-60" disabled={saving}>{m.rules_save()}</button>{/if}
			</form>
		{/if}
	</div>
</div>
