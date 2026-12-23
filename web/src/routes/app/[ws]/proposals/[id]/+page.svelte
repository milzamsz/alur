<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { ApiError, client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { confirmDialog } from '#lib/confirm.svelte';
	import { Button } from '#lib/components/ui/button';
	import MarkdownView from '#lib/markdown-view.svelte';
	import ListSkeleton from '#lib/components/list-skeleton.svelte';
	import { deselect, impact, initialSelection, kindOrder, missingDeps, select, type Impact, type OpView, type Proposal } from '#lib/proposals/model';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { toast } from 'svelte-sonner';
	import { onMount } from 'svelte';
	import ArrowLeftIcon from '@lucide/svelte/icons/arrow-left';

	type Target = string | { ref: string };
	type Op = {
		title?: string;
		description?: string;
		priority?: string;
		state?: string;
		type?: string;
		labels?: string[];
		add_labels?: string[];
		remove_labels?: string[];
		parent?: Target;
		acceptance_criteria?: string[];
		target?: Target;
		from?: Target;
		to?: Target;
		relation?: string;
		work_item?: Target;
		page_id?: Target;
		content?: string;
		items?: string[];
	};

	const slug = $derived(page.params.ws ?? '');
	const id = $derived(page.params.id ?? '');
	// One key for this screen: pressing Apply again after a lost answer is recognised as the same attempt.
	const attempt = crypto.randomUUID();

	let proposal = $state<Proposal | null>(null);
	let selected = $state(new Set<string>());
	let loading = $state(true);
	let error = $state('');
	let busy = $state(false);

	const ops = $derived(proposal?.operations ?? []);
	const proposed = $derived(proposal?.status === 'proposed');
	const counts = $derived(impact(ops, selected));
	const groups = $derived(kindOrder.map((kind) => ({ kind, ops: ops.filter((o) => o.kind === kind) })).filter((g) => g.ops.length > 0));

	const statusLabel = (s: string) => ({ proposed: m.prop_status_proposed(), applied: m.prop_status_applied(), rejected: m.prop_status_rejected() })[s] ?? s;
	const kindLabel = (k: string) =>
		({
			create_work_item: m.prop_kind_create_work_item(),
			update_work_item: m.prop_kind_update_work_item(),
			add_relation: m.prop_kind_add_relation(),
			create_page: m.prop_kind_create_page(),
			link_page: m.prop_kind_link_page(),
			add_criteria: m.prop_kind_add_criteria()
		})[k] ?? k;
	const fieldLabel = (f: string) => ({ title: m.prop_field_title(), description: m.prop_field_description(), priority: m.prop_field_priority(), state: m.prop_field_state(), labels: m.prop_field_labels() })[f] ?? f;
	const relationLabel = (r: string | undefined) => ({ blocks: m.prop_rel_blocks(), blocked_by: m.prop_rel_blocked_by(), relates_to: m.prop_rel_relates_to(), duplicates: m.prop_rel_duplicates() })[r ?? ''] ?? r ?? '';
	const when = (iso: string) => new Intl.DateTimeFormat(getLocale(), { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }).format(new Date(iso));
	const opOf = (o: OpView) => o.op as unknown as Op;

	const peek = (identifier: string) => {
		const i = identifier.lastIndexOf('-');
		return `/app/${slug}/projects/${identifier.slice(0, i)}/work-items?peek=${identifier.slice(i + 1)}`;
	};
	const pageHref = (pageId: string) => `/app/${slug}/wiki?page=${pageId}`;
	const isRef = (t: Target | undefined): t is { ref: string } => typeof t === 'object' && t !== null;

	function impactText(n: Impact): string {
		const parts = [
			n.items && m.prop_impact_items({ n: n.items }),
			n.updates && m.prop_impact_updates({ n: n.updates }),
			n.relations && m.prop_impact_relations({ n: n.relations }),
			n.pages && m.prop_impact_pages({ n: n.pages }),
			n.links && m.prop_impact_links({ n: n.links }),
			n.criteria && m.prop_impact_criteria({ n: n.criteria })
		].filter(Boolean);
		return parts.length ? parts.join(', ') : m.prop_impact_none();
	}

	async function load() {
		try {
			proposal = await ok(client.GET('/api/v2/workspaces/{ws}/proposals/{id}', { params: { path: { ws: slug, id } } }));
			selected = initialSelection(proposal.operations);
			error = '';
		} catch (e) {
			error = e instanceof ApiError && e.status === 404 ? m.prop_gone() : errorText(e, m.prop_error_load());
		} finally {
			loading = false;
		}
	}
	onMount(load);

	function toggle(ref: string, on: boolean) {
		selected = on ? select(ops, selected, ref) : deselect(ops, selected, ref);
	}

	async function apply() {
		if (!proposal || busy || selected.size === 0) return;
		const refs = ops.filter((o) => selected.has(o.ref)).map((o) => o.ref);
		const sure = await confirmDialog({ title: m.prop_confirm_apply_title({ n: refs.length }), description: m.prop_confirm_apply({ impact: impactText(counts) }), action: m.prop_apply(), danger: false });
		if (!sure) return;
		busy = true;
		try {
			proposal = await ok(client.POST('/api/v2/workspaces/{ws}/proposals/{id}/apply', { params: { path: { ws: slug, id } }, body: { refs, idempotency_key: attempt } }));
			toast.success(m.prop_applied_ok());
		} catch (e) {
			error = e instanceof ApiError ? (e.code === 'stale' ? m.prop_err_stale() : e.status === 422 ? m.prop_err_deps() : errorText(e, m.prop_err_apply())) : errorText(e, m.prop_err_apply());
			if (e instanceof ApiError && e.code === 'stale') await load();
		} finally {
			busy = false;
		}
	}

	async function reject() {
		if (!proposal || busy) return;
		if (!(await confirmDialog({ title: m.prop_confirm_reject_title(), description: m.prop_confirm_reject(), action: m.prop_reject() }))) return;
		busy = true;
		try {
			proposal = await ok(client.POST('/api/v2/workspaces/{ws}/proposals/{id}/reject', { params: { path: { ws: slug, id } } }));
			error = '';
			toast.success(m.prop_rejected_ok());
		} catch (e) {
			error = errorText(e, m.prop_err_reject());
		} finally {
			busy = false;
		}
	}

	// What an applied operation did, by its ref.
	const resultOf = (ref: string) => proposal?.result?.applied.find((a) => a.ref === ref);
</script>

{#snippet item(t: Target | undefined)}
	{#if isRef(t)}<span class="italic">{m.prop_new_item({ ref: t.ref })}</span>{:else if t}<a class="font-mono text-xs hover:underline" href={peek(t)}>{t}</a>{/if}
{/snippet}

{#snippet text(label: string, value: string)}
	<details class="mt-1 text-sm">
		<summary class="cursor-pointer text-muted-foreground">{label}</summary>
		<div class="mt-1 rounded-md bg-muted/50 p-2"><MarkdownView text={value} /></div>
	</details>
{/snippet}

{#snippet detail(o: OpView)}
	{@const op = opOf(o)}
	{#if o.kind === 'create_work_item'}
		<p class="font-medium">{op.title}</p>
		<p class="text-xs text-muted-foreground">
			{#if op.parent}{m.prop_parent({ item: isRef(op.parent) ? m.prop_new_item({ ref: op.parent.ref }) : op.parent })}{/if}
			{#if op.priority} · {m.prop_priority({ priority: op.priority })}{/if}
			{#if op.type} · {m.prop_type({ type: op.type })}{/if}
			{#if op.labels?.length} · {m.prop_labels({ labels: op.labels.join(', ') })}{/if}
		</p>
		{#if op.description}{@render text(m.prop_description(), op.description)}{/if}
		{#if op.acceptance_criteria?.length}
			<p class="mt-1 text-xs text-muted-foreground">{m.prop_criteria()}</p>
			<ul class="list-disc pl-5 text-sm">{#each op.acceptance_criteria as c, i (i)}<li>{c}</li>{/each}</ul>
		{/if}
	{:else if o.kind === 'update_work_item'}
		<p class="font-medium">{m.prop_update_item({ item: '' })}{@render item(op.target)}</p>
		{#if o.changes.length}
			<table class="mt-1 w-full text-sm">
				<thead class="text-left text-xs text-muted-foreground">
					<tr><th class="w-24 py-1 pr-2 font-medium" scope="col"></th><th class="py-1 pr-2 font-medium" scope="col">{proposed ? m.prop_now() : ''}</th><th class="py-1 font-medium" scope="col">{m.prop_proposed()}</th></tr>
				</thead>
				<tbody>
					{#each o.changes as c (c.field)}
						<tr class="align-top">
							<th class="py-1 pr-2 text-left font-normal text-muted-foreground" scope="row">{fieldLabel(c.field)}</th>
							<td class="py-1 pr-2 whitespace-pre-wrap break-words {proposed ? '' : 'text-muted-foreground'}">{proposed ? c.before || m.prop_empty_value() : ''}</td>
							<td class="py-1 font-medium whitespace-pre-wrap break-words">{c.after || m.prop_empty_value()}</td>
						</tr>
					{/each}
				</tbody>
			</table>
		{/if}
	{:else if o.kind === 'add_relation'}
		<p class="font-medium">{@render item(op.from)} {relationLabel(op.relation)} {@render item(op.to)}</p>
	{:else if o.kind === 'link_page'}
		<p class="font-medium">
			{#if isRef(op.page_id)}{m.prop_new_page({ ref: op.page_id.ref })}{:else if op.page_id}<a class="hover:underline" href={pageHref(op.page_id)}>{m.prop_open_page()}</a>{/if}
			→ {@render item(op.work_item)}
		</p>
	{:else if o.kind === 'create_page'}
		<p class="font-medium">{op.title}</p>
		{#if op.work_item}<p class="text-xs text-muted-foreground">{m.prop_page_link_to({ item: isRef(op.work_item) ? m.prop_new_item({ ref: op.work_item.ref }) : op.work_item })}</p>{/if}
		{#if op.content}{@render text(m.prop_description(), op.content)}{/if}
	{:else if o.kind === 'add_criteria'}
		<p class="font-medium">{m.prop_add_criteria({ item: '' })}{@render item(op.work_item)}</p>
		<ul class="list-disc pl-5 text-sm">{#each op.items ?? [] as c, i (i)}<li>{c}</li>{/each}</ul>
	{/if}
{/snippet}

<div class="flex h-full flex-col">
	<header class="flex h-12 shrink-0 items-center gap-2 border-b px-4">
		<a href="/app/{slug}/proposals" class="inline-flex items-center gap-1 text-sm text-muted-foreground hover:text-foreground"><ArrowLeftIcon class="size-4" aria-hidden="true" />{m.prop_back()}</a>
	</header>
	<div class="flex-1 overflow-y-auto p-4">
		<div class="mx-auto max-w-4xl">
			{#if error}<p class="mb-4 rounded-md border border-destructive/40 p-3 text-sm text-destructive" role="alert" data-testid="proposal-error">{error}</p>{/if}
			{#if loading}
				<ListSkeleton />
			{:else if proposal}
				<div class="flex flex-wrap items-start justify-between gap-3">
					<div class="min-w-0">
						<h1 class="text-xl font-semibold break-words" data-testid="proposal-title">{proposal.title}</h1>
						<p class="mt-1 text-sm text-muted-foreground">
							<span class="font-mono">{proposal.project.identifier}</span> {proposal.project.name} · {m.prop_by({ name: proposal.created_by, when: when(proposal.created_at) })}
						</p>
					</div>
					<span class="rounded-full border px-2.5 py-0.5 text-sm" data-testid="proposal-status">{statusLabel(proposal.status)}</span>
				</div>
				{#if proposal.decided_at}
					<p class="mt-1 text-sm text-muted-foreground">{m.prop_decided({ status: statusLabel(proposal.status), name: proposal.decided_by, when: when(proposal.decided_at) })}</p>
				{/if}
				{#if proposal.status === 'rejected'}<p class="mt-3 rounded-md bg-muted p-3 text-sm" role="status">{m.prop_banner_rejected()}</p>{/if}

				{#if proposal.source_idea}
					<section class="mt-6" aria-labelledby="prop-idea">
						<h2 id="prop-idea" class="text-sm font-medium">{m.prop_idea()}</h2>
						<div class="mt-1 rounded-md border bg-card p-3"><MarkdownView text={proposal.source_idea} /></div>
					</section>
				{/if}
				{#if proposal.summary}
					<section class="mt-4" aria-labelledby="prop-summary">
						<h2 id="prop-summary" class="text-sm font-medium">{m.prop_summary()}</h2>
						<div class="mt-1"><MarkdownView text={proposal.summary} /></div>
					</section>
				{/if}
				{#if proposal.assumptions.length}
					<section class="mt-4 rounded-md border border-amber-500/40 bg-amber-500/5 p-3" aria-labelledby="prop-assume" data-testid="proposal-assumptions">
						<h2 id="prop-assume" class="text-sm font-medium">{m.prop_assumptions()}</h2>
						<p class="text-xs text-muted-foreground">{m.prop_assumptions_help()}</p>
						<ul class="mt-2 list-disc pl-5 text-sm">{#each proposal.assumptions as a, i (i)}<li>{a}</li>{/each}</ul>
					</section>
				{/if}
				{#if proposal.new_labels.length}
					<section class="mt-4" aria-labelledby="prop-labels">
						<h2 id="prop-labels" class="text-sm font-medium">{m.prop_new_labels()}</h2>
						<p class="text-xs text-muted-foreground">{m.prop_new_labels_help()}</p>
						<ul class="mt-1 flex flex-wrap gap-1.5">{#each proposal.new_labels as l (l.name)}<li class="rounded-full border px-2 py-0.5 text-xs">{l.name}</li>{/each}</ul>
					</section>
				{/if}

				<section class="mt-6" aria-labelledby="prop-changes">
					<h2 id="prop-changes" class="text-sm font-medium">{m.prop_changes()}</h2>
					{#if proposed}<p class="text-xs text-muted-foreground">{m.prop_changes_help()}</p>{/if}
					{#each groups as g (g.kind)}
						<div class="mt-3 overflow-x-auto rounded-md border" data-testid="proposal-group-{g.kind}">
							<table class="w-full min-w-[30rem] text-sm">
								<caption class="border-b bg-muted/40 px-3 py-1.5 text-left text-xs font-medium">{kindLabel(g.kind)} ({g.ops.length})</caption>
								<thead class="sr-only"><tr><th scope="col">{m.prop_col_select()}</th><th scope="col">{m.prop_col_ref()}</th><th scope="col">{m.prop_col_change()}</th></tr></thead>
								<tbody class="divide-y">
									{#each g.ops as o (o.ref)}
										{@const missing = missingDeps(ops, selected, o.ref)}
										{@const res = resultOf(o.ref)}
										<tr class="align-top" data-testid="proposal-op" data-ref={o.ref}>
											<td class="w-10 py-2 pl-3">
												{#if proposed}
													<input
														type="checkbox"
														class="mt-1 size-4"
														checked={selected.has(o.ref)}
														disabled={busy || o.stale || (missing.length > 0 && !selected.has(o.ref))}
														aria-label={m.prop_select({ ref: o.ref })}
														onchange={(e) => toggle(o.ref, e.currentTarget.checked)}
													/>
												{:else if res}
													<span aria-hidden="true">✓</span>
												{/if}
											</td>
											<td class="w-28 py-2 pr-2 font-mono text-xs text-muted-foreground break-all">{o.ref}</td>
											<td class="min-w-0 py-2 pr-3">
												{@render detail(o)}
												{#if o.stale && proposed}<p class="mt-1 text-xs text-destructive"><span class="rounded border border-destructive/50 px-1.5 py-0.5 font-medium">{m.prop_stale()}</span> {m.prop_stale_help()}</p>{/if}
												{#if proposed && missing.length > 0}<p class="mt-1 text-xs text-muted-foreground">{m.prop_needs({ refs: missing.join(', ') })}</p>{/if}
												{#if res}
													<p class="mt-1 text-xs text-muted-foreground" data-testid="proposal-op-result">
														{#if res.note}{m.prop_result_related()}
														{:else if res.kind === 'create_work_item' && res.identifier}<a class="hover:underline" href={peek(res.identifier)}>{m.prop_result_created({ id: res.identifier })}</a>
														{:else if res.kind === 'update_work_item' && res.identifier}<a class="hover:underline" href={peek(res.identifier)}>{m.prop_result_changed({ id: res.identifier })}</a>
														{:else if res.kind === 'create_page' && res.page_id}<a class="hover:underline" href={pageHref(res.page_id)}>{m.prop_result_page()}</a>
														{:else if res.kind === 'link_page'}{m.prop_result_page_linked()}
														{:else if res.kind === 'add_criteria' && res.identifier}{m.prop_result_added({ id: res.identifier })}
														{:else if res.identifier}<a class="hover:underline" href={peek(res.identifier)}>{m.prop_result_related_item({ id: res.identifier })}</a>{/if}
													</p>
												{/if}
											</td>
										</tr>
									{/each}
								</tbody>
							</table>
						</div>
					{/each}
				</section>

				{#if proposal.result && proposal.result.skipped.length}
					<p class="mt-3 text-sm text-muted-foreground" data-testid="proposal-skipped">{m.prop_skipped({ refs: proposal.result.skipped.join(', ') })}</p>
				{/if}

				{#if proposed}
					<div class="sticky bottom-0 -mx-4 mt-6 flex flex-wrap items-center justify-between gap-3 border-t bg-background px-4 py-3">
						<p class="text-sm" aria-live="polite" data-testid="proposal-impact">
							{#if selected.size}<span class="text-muted-foreground">{m.prop_impact()}</span> {impactText(counts)}.{:else}{m.prop_impact_none()}{/if}
						</p>
						<div class="flex gap-2">
							<Button variant="outline" disabled={busy} onclick={reject}>{m.prop_reject()}</Button>
							<Button disabled={busy || selected.size === 0} onclick={apply} data-testid="proposal-apply">{busy ? m.prop_applying() : m.prop_apply()}</Button>
						</div>
					</div>
				{/if}
			{/if}
		</div>
	</div>
</div>

<svelte:head><title>{proposal ? `${proposal.title} · ` : ''}{m.title_proposals()}</title></svelte:head>
