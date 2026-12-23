<script lang="ts">
	import { confirmDialog } from '#lib/confirm.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { errorText } from '#lib/errors';
	import { ApiError, client, ok } from '#lib/api';
	import { session } from '#lib/session.svelte';
	import { workspace } from '#lib/workspace.svelte';
	import { Button } from '#lib/components/ui/button';
	import { Input } from '#lib/components/ui/input';
	import type { Invitation, InvitationInput, Member, ProjectGrant } from '#lib/types';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { createForm } from '#lib/forms/form.svelte';
	import FieldError from '#lib/forms/field-error.svelte';
	import { invite as inviteSchema } from '#lib/forms/schemas';

	const slug = $derived(page.params.ws ?? '');
	const base = $derived(`/workspaces/${slug}`);
	const me = $derived(session.workspaces.find((w) => w.slug === slug));
	const canManage = $derived(me?.role === 'owner' || me?.role === 'admin');

	let members = $state<Member[]>([]);
	let invites = $state<Invitation[]>([]);
	let email = $state('');
	let role = $state<InvitationInput['role']>('member');
	let projectRef = $state('');
	let projectRole = $state<ProjectGrant['role']>('viewer');

	async function load() {
		members = (await ok(client.GET('/api/v2/workspaces/{ws}/members', { params: { path: { ws: slug } } }))).items;
		if (canManage) invites = (await ok(client.GET('/api/v2/workspaces/{ws}/invitations', { params: { path: { ws: slug } } }))).items;
	}
	onMount(load);

	const roleNames: Record<string, () => string> = { owner: m.members_role_owner, admin: m.members_role_admin, member: m.members_role_member, guest: m.members_role_guest };
	const roleName = (r: string) => roleNames[r]?.() ?? r;
	const fail = (e: unknown, fallback: string) => toast.error(errorText(e, fallback));

	const form = createForm({
		schema: inviteSchema,
		values: () => ({ email, role, projectRef, projectRole }),
		fallback: m.members_error_invite(),
		submit: async (v) => {
			const body: InvitationInput = { email: v.email, role: v.role, ...(v.role === 'guest' ? { projects: [{ project: v.projectRef, role: v.projectRole }] } : {}) };
			await ok(client.POST('/api/v2/workspaces/{ws}/invitations', { params: { path: { ws: slug } }, body }));
			toast.success(m.members_invited({ email: v.email }));
			email = '';
			await load();
		}
	});
	async function setRole(mb: Member, r: Member['role']) {
		try {
			await ok(client.PATCH('/api/v2/workspaces/{ws}/members/{user}', { params: { path: { ws: slug, user: mb.user_id } }, body: { role: r } }));
		} catch (err) {
			fail(err, m.members_error_role());
		}
		await load();
	}
	async function remove(mb: Member) {
		const self = mb.user_id === session.me?.id;
		if (!(await confirmDialog({ title: self ? m.members_confirm_leave() : m.members_confirm_remove({ email: mb.email }), action: self ? m.confirm_leave() : m.confirm_remove() }))) return;
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/members/{user}', { params: { path: { ws: slug, user: mb.user_id } } }));
		} catch (err) {
			fail(err, m.members_error_remove());
		}
		await load();
	}
	async function cancel(i: Invitation) {
		await ok(client.DELETE('/api/v2/workspaces/{ws}/invitations/{id}', { params: { path: { ws: slug, id: i.id } } }));
		await load();
	}
</script>

<div class="h-full overflow-y-auto">
	<div>
		<div class="mx-auto max-w-3xl space-y-8 px-6 py-8">
			{#if canManage}
				<section>
					<h2 class="mb-3 text-sm font-medium">{m.members_invite()}</h2>
					<form class="flex flex-wrap items-center gap-2" onsubmit={form.submit} novalidate>
						<Input class="w-64" type="email" {...form.field('email')} placeholder={m.members_email_placeholder()} aria-label={m.members_email_label()} bind:value={email} />
						<select class="h-9 rounded-md border bg-background px-2 text-sm" name="role" aria-label={m.members_role()} bind:value={role}>
							<option value="member">{m.members_option_member()}</option>
							{#if me?.role === 'owner'}<option value="admin">{m.members_option_admin()}</option>{/if}
							<option value="guest">{m.members_option_guest()}</option>
						</select>
						{#if role === 'guest'}
							<select class="h-9 rounded-md border bg-background px-2 text-sm" {...form.field('projectRef')} aria-label={m.members_project_label()} bind:value={projectRef}>
								<option value="">{m.members_project_placeholder()}</option>
								{#each workspace.projects as p (p.id)}<option value={p.identifier}>{p.name}</option>{/each}
							</select>
							<select class="h-9 rounded-md border bg-background px-2 text-sm" aria-label={m.members_guest_access()} bind:value={projectRole}>
								<option value="viewer">{m.members_can_view()}</option>
								<option value="commenter">{m.members_can_comment()}</option>
								<option value="editor">{m.members_can_edit()}</option>
							</select>
						{/if}
						<Button type="submit" aria-busy={form.busy} disabled={form.busy}>{m.members_send()}</Button>
						<div class="basis-full">
							<FieldError name="email" error={form.errors.email} />
							<FieldError name="projectRef" error={form.errors.projectRef} />
							{#if form.formError && !form.errors.email && !form.errors.projectRef}<p class="text-sm text-destructive" role="alert">{form.formError}</p>{/if}
						</div>
					</form>
				</section>
			{/if}

			<section>
				<h2 class="mb-3 text-sm font-medium">{m.members_people()} <span class="text-muted-foreground">{members.length}</span></h2>
				<ul class="divide-y rounded-lg border" data-testid="members">
					{#each members as mb (mb.user_id)}
						<li class="flex items-center gap-3 px-4 py-3 text-sm">
							<span class="grid size-7 place-items-center rounded-full bg-muted text-xs font-medium">{(mb.name || mb.email)[0].toUpperCase()}</span>
							<span class="min-w-0 flex-1 truncate">{mb.email}{mb.user_id === session.me?.id ? m.members_you() : ''}</span>
							{#if canManage && mb.user_id !== session.me?.id}
								<select class="h-8 rounded-md border bg-background px-2 text-xs" aria-label={m.members_role_of({ email: mb.email })} value={mb.role} onchange={(e) => setRole(mb, e.currentTarget.value as Member['role'])}>
									{#each ['owner', 'admin', 'member', 'guest'] as r (r)}<option value={r}>{roleName(r)}</option>{/each}
								</select>
							{:else}
								<span class="text-xs text-muted-foreground">{roleName(mb.role)}</span>
							{/if}
							{#if canManage || mb.user_id === session.me?.id}
								<button class="text-xs text-muted-foreground hover:text-destructive" onclick={() => remove(mb)}>{mb.user_id === session.me?.id ? m.members_leave() : m.members_remove()}</button>
							{/if}
						</li>
					{/each}
				</ul>
			</section>

			{#if canManage && invites.length}
				<section>
					<h2 class="mb-3 text-sm font-medium">{m.members_pending()}</h2>
					<ul class="divide-y rounded-lg border" data-testid="invitations">
						{#each invites as i (i.id)}
							<li class="flex items-center gap-3 px-4 py-3 text-sm">
								<span class="flex-1 truncate">{i.email}</span>
								<span class="text-xs text-muted-foreground">{roleName(i.role)}{i.projects?.length ? ` · ${i.projects.map((p) => p.identifier).join(', ')}` : ''}</span>
								<button class="text-xs text-muted-foreground hover:text-destructive" onclick={() => cancel(i)}>{m.members_cancel()}</button>
							</li>
						{/each}
					</ul>
				</section>
			{/if}
		</div>
	</div>
</div>

<svelte:head>
	<title>{m.title_members()}</title>
</svelte:head>
