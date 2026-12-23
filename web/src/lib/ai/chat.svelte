<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { ai, assistant, loadAi, loadThreads } from '#lib/ai.svelte';
	import type { components } from '#lib/api/schema';
	import SendIcon from '@lucide/svelte/icons/arrow-up';
	import { applyAction, undoAction, type Action } from './plan';
	import { attachFile, attachTypes, kindOf, maxAttachFiles, type Attached } from './attach';
	import PaperclipIcon from '@lucide/svelte/icons/paperclip';
	import XIcon from '@lucide/svelte/icons/x';
	import MarkdownView from '#lib/markdown-view.svelte';
	import { toast } from 'svelte-sonner';

	type Message = components['schemas']['AiMessage'];
	type Source = components['schemas']['AiSource'];
	// A conversation with the assistant: the messages so far, and a box to say more. It continues a conversation when it is
	// given one, starts one with the first answer, and tells its page about it so the address can follow.
	let { slug, thread = null, initial = '', page = null, onthread, suggestions = [] }: { slug: string; thread?: string | null; initial?: string; page?: string | null; onthread?: (id: string) => void; suggestions?: string[] } = $props();

	let current = $state<string | null>(null);
	let messages = $state<Message[]>([]);
	let question = $state('');
	let error = $state('');
	let busy = $state(false);
	let agents = $state<components['schemas']['AiAgent'][]>([]);
	let agent = $state('');
	// Build mode: the assistant proposes, and a person applies what they want. What each proposal came to is kept by index.
	let mode = $state<'ask' | 'build' | 'autopilot'>('ask');
	let plans = $state<Record<string, { actions: Action[]; done: Record<number, { label: string; href: string } | string> }>>({});
	let models = $state<{ id: string; name: string; model: string; default: boolean }[]>([]);
	let model = $state('');
	let end: HTMLElement | undefined = $state();
	// Files that go with the next question (Ask mode): put in the bucket as they are chosen, then named by id.
	let files = $state<Attached[]>([]);
	let uploading = $state(0);
	let picker: HTMLInputElement | undefined = $state();
	async function addFiles(list: FileList | File[] | null) {
		for (const f of Array.from(list ?? [])) {
			if (files.length + uploading >= maxAttachFiles) {
				error = m.att_too_many({ count: maxAttachFiles });
				break;
			}
			const kind = kindOf(f);
			if (kind !== 'ok') {
				error = kind === 'big' ? m.att_too_big() : m.att_wrong_type();
				continue;
			}
			error = '';
			uploading++;
			try {
				files = [...files, await attachFile(slug, f)];
			} catch (err) {
				error = errorText(err, m.att_error());
			} finally {
				uploading--;
			}
		}
	}
	const paste = (e: ClipboardEvent) => {
		const pics = Array.from(e.clipboardData?.files ?? []).filter((f) => attachTypes.includes(f.type));
		if (mode === 'ask' && pics.length) {
			e.preventDefault();
			addFiles(pics);
		}
	};
	const drop = (e: DragEvent) => {
		if (mode !== 'ask' || !e.dataTransfer?.files.length) return;
		e.preventDefault();
		addFiles(e.dataTransfer.files);
	};
	$effect(() => loadAi(slug));
	$effect(() => {
		if (!ai.enabled) return;
		ok(client.GET('/api/v2/workspaces/{ws}/ai/agents', { params: { path: { ws: slug } } }))
			.then((r) => (agents = r.items))
			.catch(() => (agents = []));
	});
	$effect(() => {
		if (!ai.enabled) return;
		ok(client.GET('/api/v2/workspaces/{ws}/ai/models', { params: { path: { ws: slug } } }))
			.then((r) => (models = r.items))
			.catch(() => (models = []));
	});
	$effect(() => {
		current = thread;
		if (!thread) {
			messages = [];
			return;
		}
		ok(client.GET('/api/v2/workspaces/{ws}/ai/threads/{id}', { params: { path: { ws: slug, id: thread } } }))
			.then((r) => {
				messages = r.messages;
				// a plan comes back with what was made from it, so it is not offered twice
				for (const msg of r.messages) {
					if (msg.plan) plans[msg.id] = { actions: msg.plan.actions, done: Object.fromEntries(Object.entries(msg.plan.applied).map(([i, v]) => [Number(i), v])) };
				}
			})
			.catch(() => (messages = []));
	});
	$effect(() => {
		messages.length;
		busy;
		end?.scrollIntoView({ block: 'end' });
	});

	let sent = false;
	// A question that comes with the page (a skill, a suggestion) is asked as soon as the assistant is known to be on.
	$effect(() => {
		if (initial && ai.enabled && !sent && !thread) {
			sent = true;
			send(initial);
		}
	});

	async function send(text: string) {
		const q = text.trim();
		if (q.length < 3 || busy) return;
		busy = true;
		error = '';
		question = '';
		const at = new Date().toISOString();
		const carried = mode === 'ask' ? files : [];
		if (mode === 'ask') files = [];
		messages = [...messages, { id: 'q' + at, role: 'user', body: q, sources: [], attachments: carried.map((f) => ({ id: f.id, filename: f.name, content_type: f.type, size: f.size })), created_at: at }];
		try {
			if (mode === 'build' || mode === 'autopilot') {
				const r = await ok(client.POST('/api/v2/workspaces/{ws}/ai/build', { params: { path: { ws: slug } }, body: { question: q, ...(current ? { thread_id: current } : {}), ...(page ? { page_id: page } : {}), ...(model ? { model_id: model } : {}) } }));
				const id = r.message_id ?? 'a' + at;
				plans[id] = { actions: r.actions, done: {} };
				messages = [...messages, { id, role: 'assistant', body: r.actions.length ? r.summary : r.summary || m.bd_none(), sources: [], attachments: [], created_at: at }];
				if (r.thread_id) {
					const fresh = !current;
					current = assistant.thread = r.thread_id;
					loadThreads(slug);
					if (fresh && mode === 'build') onthread?.(r.thread_id); // the plan is kept, so the conversation can have its own address
				}
				if (mode === 'autopilot') await applyAll(id); // the person chose to let it make what it proposes
				return;
			}
			const r = await ok(client.POST('/api/v2/workspaces/{ws}/ai/ask', { params: { path: { ws: slug } }, body: { question: q, ...(agent ? { agent_id: agent } : {}), ...(current ? { thread_id: current } : {}), ...(page ? { page_id: page } : {}), ...(model ? { model_id: model } : {}), ...(carried.length ? { attachment_ids: carried.map((f) => f.id) } : {}) } }));
			messages = [...messages, { id: 'a' + at, role: 'assistant', body: r.text || m.ai_nothing(), sources: r.sources, attachments: [], created_at: at }];
			if (r.thread_id) {
				const fresh = !current;
				current = assistant.thread = r.thread_id;
				loadThreads(slug);
				if (fresh) onthread?.(r.thread_id);
			}
		} catch (err) {
			error = errorText(err, m.ai_error());
		} finally {
			busy = false;
		}
	}
	async function apply(id: string, i: number) {
		const plan = plans[id];
		if (!plan || plan.done[i]) return;
		try {
			const made = await applyAction(slug, plan.actions[i]);
			plan.done[i] = made;
			if (current && !id.startsWith('a20')) await ok(client.PUT('/api/v2/workspaces/{ws}/ai/threads/{id}/messages/{mid}/applied', { params: { path: { ws: slug, id: current, mid: id } }, body: { index: i, label: made.label, href: made.href } })).catch(() => undefined);
		} catch (err) {
			plan.done[i] = m.bd_failed({ error: errorText(err, m.ai_error()) });
		}
	}
	// Takes back what an action made, and the plan offers it again.
	async function undo(id: string, i: number) {
		const res = plans[id]?.done[i];
		if (!res || typeof res === 'string') return;
		try {
			await undoAction(slug, res);
			delete plans[id].done[i];
			if (current && !id.startsWith('a20')) await ok(client.DELETE('/api/v2/workspaces/{ws}/ai/threads/{id}/messages/{mid}/applied/{index}', { params: { path: { ws: slug, id: current, mid: id, index: i } } })).catch(() => undefined);
			toast.success(m.bd_undone());
		} catch (err) {
			toast.error(errorText(err, m.ai_error()));
		}
	}
	async function applyAll(id: string) {
		for (let i = 0; i < (plans[id]?.actions.length ?? 0); i++) await apply(id, i);
	}
	const actionTitle = (a: Action) => (a.type === 'create_work_item' ? `${a.project} · ${a.title}` : a.type === 'create_page' ? a.title : a.body) ?? '';
	const actionKind = (a: Action) => (a.type === 'create_work_item' ? m.bd_work_item({ project: a.project ?? '' }) : a.type === 'create_page' ? m.bd_page() : m.bd_sticky());
	const href = (s: Source) => (s.kind === 'work_item' ? `/app/${slug}/projects/${s.identifier.split('-')[0]}/work-items?peek=${s.identifier.split('-')[1]}` : s.kind === 'page' ? `/app/${slug}/wiki?page=${s.id}` : `/app/${slug}/projects/${s.identifier}/overview`);
	const keydown = (e: KeyboardEvent) => {
		if (e.key === 'Enter' && !e.shiftKey) {
			e.preventDefault();
			send(question);
		}
	};
</script>

{#if ai.enabled}
	<div class="flex min-h-0 flex-col gap-4" data-testid="chat">
		{#if messages.length}
			<ol class="space-y-4" aria-live="polite">
				{#each messages as msg (msg.id)}
					<li class={msg.role === 'user' ? 'flex justify-end' : ''} data-role={msg.role}>
						{#if msg.role === 'user'}
							<div class="flex max-w-[85%] flex-col items-end gap-1.5">
								{#if msg.attachments.length}
									<ul class="flex flex-wrap justify-end gap-1.5" aria-label={m.att_label()} data-testid="message-files">
										{#each msg.attachments as f (f.id)}<li><a class="inline-flex max-w-48 items-center gap-1 truncate rounded-md border px-2 py-0.5 text-xs hover:bg-foreground/[.04]" href="/api/v2/workspaces/{slug}/ai/attachments/{f.id}/content" target="_blank" rel="noopener"><PaperclipIcon class="size-3 shrink-0" /><span class="truncate">{f.filename}</span></a></li>{/each}
									</ul>
								{/if}
								<p class="whitespace-pre-wrap rounded-2xl bg-muted px-3.5 py-2 text-sm">{msg.body}</p>
							</div>
						{:else}
							<div class="space-y-2 text-sm" data-testid="ai-answer">
								<MarkdownView text={msg.body} />
								{#if plans[msg.id]?.actions.length}
									<ul class="space-y-2" data-testid="plan" aria-label={m.bd_plan()}>
										{#each plans[msg.id].actions as act, i (i)}
											{@const res = plans[msg.id].done[i]}
											<li class="rounded-lg border p-3">
												<div class="text-xs text-muted-foreground">{actionKind(act)}</div>
												<div class="font-medium">{actionTitle(act)}</div>
												{#if act.description || act.content}<p class="mt-1 line-clamp-3 whitespace-pre-wrap text-xs text-muted-foreground">{act.description || act.content}</p>{/if}
												<div class="mt-2 flex items-center gap-2">
													{#if res && typeof res !== 'string'}<span class="text-xs text-muted-foreground">{m.bd_applied()}</span><a class="text-xs underline-offset-2 hover:underline" href={res.href}>{m.bd_open()} {res.label}</a><button type="button" class="text-xs text-muted-foreground underline-offset-2 hover:underline" onclick={() => undo(msg.id, i)}>{m.bd_undo()}</button>
													{:else if typeof res === 'string'}<span role="alert" class="text-xs text-destructive">{res}</span>
													{:else}<button type="button" class="h-7 rounded-md border px-2.5 text-xs hover:bg-foreground/[.04]" onclick={() => apply(msg.id, i)}>{m.bd_apply()}</button>{/if}
												</div>
											</li>
										{/each}
									</ul>
									{#if plans[msg.id].actions.length > 1}<button type="button" class="h-8 rounded-md bg-primary px-3 text-xs font-medium text-primary-foreground" onclick={() => applyAll(msg.id)}>{m.bd_apply_all()}</button>{/if}
								{/if}
								{#if msg.sources.length}
									<div><h2 class="mb-1 text-xs font-medium text-muted-foreground">{m.ai_sources()}</h2>
										<ul class="space-y-0.5">{#each msg.sources as s (s.id)}<li><a class="underline-offset-2 hover:underline" href={href(s)}>{s.identifier} {s.title}</a></li>{/each}</ul></div>
								{/if}
							</div>
						{/if}
					</li>
				{/each}
				{#if busy}<li class="text-sm text-muted-foreground" role="status">{m.ai_asking()}</li>{/if}
			</ol>
		{/if}
		{#if error}<p role="alert" class="text-sm text-destructive">{error}</p>{/if}
		<form class="rounded-2xl border bg-background p-3 shadow-sm" onsubmit={(e) => { e.preventDefault(); send(question); }} ondragover={(e) => mode === 'ask' && e.preventDefault()} ondrop={drop}>
			{#if files.length || uploading}
				<ul class="mb-2 flex flex-wrap gap-1.5" aria-label={m.att_label()} data-testid="composer-files">
					{#each files as f (f.id)}
						<li class="inline-flex max-w-48 items-center gap-1 rounded-md border py-0.5 pl-2 pr-1 text-xs"><span class="truncate">{f.name}</span><button type="button" class="grid size-4 place-items-center rounded hover:bg-foreground/[.08]" aria-label={m.att_remove({ name: f.name })} onclick={() => (files = files.filter((x) => x.id !== f.id))}><XIcon class="size-3" /></button></li>
					{/each}
					{#if uploading}<li class="text-xs text-muted-foreground" role="status">{m.att_uploading()}</li>{/if}
				</ul>
			{/if}
			{#if page}<span class="mb-2 inline-flex items-center gap-1 rounded-md border px-2 py-0.5 text-xs" data-testid="chat-page">{m.aiw_this_page()}</span>{/if}
			<textarea class="block max-h-40 min-h-12 w-full resize-none bg-transparent text-sm outline-none" rows="2" aria-label={m.ai_question()} placeholder={m.aiw_placeholder()} maxlength="500" bind:value={question} onkeydown={keydown} onpaste={paste}></textarea>
			<div class="mt-2 flex items-center gap-2">
				{#if mode === 'ask'}
					<input bind:this={picker} type="file" class="hidden" multiple accept={attachTypes.join(',')} data-testid="chat-file-input" onchange={(e) => { addFiles(e.currentTarget.files); e.currentTarget.value = ''; }} />
					<button type="button" class="grid size-8 place-items-center rounded-md border hover:bg-foreground/[.04]" aria-label={m.att_add()} title={m.att_add()} onclick={() => picker?.click()}><PaperclipIcon class="size-4" /></button>
				{/if}
				<select class="h-8 rounded-md border bg-background px-2 text-xs" aria-label={m.bd_mode()} bind:value={mode} title={mode === 'autopilot' ? m.bd_autopilot_hint() : m.bd_hint()}><option value="ask">{m.bd_ask()}</option><option value="build">{m.bd_build()}</option><option value="autopilot">{m.bd_autopilot()}</option></select>
				{#if models.length > 1}<select class="h-8 max-w-40 rounded-md border bg-background px-2 text-xs" aria-label={m.aiw_model()} bind:value={model}><option value="">{models.find((x) => x.default)?.name ?? m.aiw_model()}</option>{#each models.filter((x) => !x.default) as x (x.id)}<option value={x.id}>{x.name}</option>{/each}</select>{/if}
				{#if agents.length}<select class="h-8 rounded-md border bg-background px-2 text-xs" aria-label={m.ai_agent()} bind:value={agent}><option value="">{m.ai_no_agent()}</option>{#each agents as g (g.id)}<option value={g.id}>{g.name}</option>{/each}</select>{/if}
				<button class="ml-auto grid h-8 min-w-8 place-items-center rounded-full bg-primary px-3 text-xs font-medium text-primary-foreground disabled:opacity-60" disabled={busy || uploading > 0 || question.trim().length < 3} aria-label={m.ai_ask()}>{#if busy}{m.ai_asking()}{:else}<SendIcon class="size-4" />{/if}</button>
			</div>
		</form>
		{#if !messages.length && suggestions.length}
			<div>
				<h2 class="mb-1 text-xs font-medium text-muted-foreground">{m.aiw_suggestions()}</h2>
				<ul class="divide-y">{#each suggestions as s (s)}<li><button type="button" class="w-full py-2.5 text-left text-sm hover:text-foreground/80" onclick={() => send(s)}>{s}</button></li>{/each}</ul>
			</div>
		{/if}
		<div bind:this={end}></div>
	</div>
{:else if ai.ready}
	<p class="rounded-lg border p-4 text-sm text-muted-foreground" data-testid="ai-off">{m.ai_off()}</p>
{/if}
