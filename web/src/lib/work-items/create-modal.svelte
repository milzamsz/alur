<script lang="ts">
	import XIcon from '@lucide/svelte/icons/x';
	import SparklesIcon from '@lucide/svelte/icons/sparkles';
	import AiCompose from '#lib/slash/ai-compose.svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { client, ok } from '#lib/api';
	import { errorText } from '#lib/errors';
	import { workspace } from '#lib/workspace.svelte';
	import { lastProject, newItem, rememberProject } from '#lib/new-item.svelte';
	import { priorities } from '#lib/types';
	import { priorityLabel } from '#lib/priority';
	import PriorityIcon from '#lib/priority-icon.svelte';
	import MultiPick from '#lib/pickers/multi-pick.svelte';
	import MemberPick from '#lib/pickers/member-pick.svelte';
	import LabelPick from '#lib/pickers/label-pick.svelte';
	import DateField from '#lib/pickers/date-field.svelte';
	import PillPicker from '#lib/pickers/pill-picker.svelte';
	import ImagePlaceholder from '#lib/editor/image-placeholder.svelte';
	import { fileApi } from '#lib/files/api';
	import { isRaster, linkName } from '#lib/files/kind';
	import { uploadFiles as putFiles, type FileInfo } from '#lib/files/upload';
	import DocumentEditor from '#lib/editor/document-editor.svelte';
	import MarkdownView from '#lib/markdown-view.svelte';
	import * as Dialog from '#lib/components/ui/dialog';
	import { Button } from '#lib/components/ui/button';
	import { Input } from '#lib/components/ui/input';
	import CircleDotIcon from '@lucide/svelte/icons/circle-dot';
	import UsersIcon from '@lucide/svelte/icons/users';
	import CalendarClockIcon from '@lucide/svelte/icons/calendar-clock';
	import CalendarIcon from '@lucide/svelte/icons/calendar';
	import TagIcon from '@lucide/svelte/icons/tag';
	import NetworkIcon from '@lucide/svelte/icons/network';
	import RepeatIcon from '@lucide/svelte/icons/repeat';
	import BoxesIcon from '@lucide/svelte/icons/boxes';
	import ShapesIcon from '@lucide/svelte/icons/shapes';
	import RulerIcon from '@lucide/svelte/icons/ruler';
	import LinkIcon from '@lucide/svelte/icons/link-2';
	import PaperclipIcon from '@lucide/svelte/icons/paperclip';
	import FileTextIcon from '@lucide/svelte/icons/file-text';
	import SubItemIcon from '@lucide/svelte/icons/network';
	import Maximize2Icon from '@lucide/svelte/icons/maximize-2';
	import Minimize2Icon from '@lucide/svelte/icons/minimize-2';
	import { toast } from 'svelte-sonner';
	import { onDestroy, tick } from 'svelte';
	import type { components } from '#lib/api/schema';

	type State = components['schemas']['State'];
	type Label = components['schemas']['Label'];
	type Cycle = components['schemas']['Cycle'];
	type Module = components['schemas']['Module'];
	type Member = components['schemas']['Member'];
	type Template = components['schemas']['Template'];

	let { slug }: { slug: string } = $props();

	// The form
	let project = $state('');
	let title = $state('');
	let description = $state('');
	let stateId = $state('');
	let priority = $state<(typeof priorities)[number]>('none');
	let assignees = $state<string[]>([]);
	let startDate = $state('');
	let dueDate = $state('');
	let labelIds = $state<string[]>([]);
	let parentKey = $state('');
	let cycleId = $state('');
	let moduleIds = $state<string[]>([]);
	let createMore = $state(false);
	let formEl: HTMLFormElement | undefined = $state();
	// Ctrl or Command with Enter creates the item from anywhere in the form.
	$effect(() => {
		const key = (e: KeyboardEvent) => {
			if (e.key === 'Enter' && (e.metaKey || e.ctrlKey) && formEl?.contains(document.activeElement)) {
				e.preventDefault();
				formEl.requestSubmit();
			}
		};
		document.addEventListener('keydown', key);
		return () => document.removeEventListener('keydown', key);
	});
	let expanded = $state(false);
	let draftId = $state<string | null>(null);
	let busy = $state(false);
	let errors = $state<{ title?: string; project?: string; parent?: string }>({});
	let titleBox = $state<HTMLInputElement | null>(null);
	let links = $state<{ url: string; title: string }[]>([]);
	let linkOpen = $state(false);
	let linkUrl = $state('');
	let linkTitle = $state('');
	let linkError = $state('');
	let parentBox = $state<HTMLInputElement | null>(null);
	let files = $state<File[]>([]);
	let imagePickerOpen = $state(false);
	let aiOpen = $state(false);
	let descriptionEditor = $state<{ appendMarkdown: (markdown: string) => void; insertFiles: (items: { name: string; url: string; image?: boolean }[], position?: number) => boolean }>();
	// What was dropped into the description: it is shown from the browser until the item exists, then uploaded and linked.
	let images = $state<{ src: string; alt: string; file: File }[]>([]);
	function clearImages() {
		for (const image of images) URL.revokeObjectURL(image.src);
		images = [];
	}
	onDestroy(clearImages);
	let previewing = $state(false);
	let fileBox = $state<HTMLInputElement | null>(null);
	let pagesOpen = $state(false);
	let pageQuery = $state('');
	let wikiPages = $state(false);
	let pageList = $state<{ id: string; title: string; project: string | null }[]>([]);
	let pageChosen = $state<string[]>([]);

	// What the chosen project offers
	let states = $state<State[]>([]);
	let labels = $state<Label[]>([]);
	let cycles = $state<Cycle[]>([]);
	let modules = $state<Module[]>([]);
	let members = $state<Member[]>([]);
	let templates = $state<Template[]>([]);
	let templateId = $state('');
	let templateBox: HTMLSelectElement | null = $state(null);
	let priorityChosen = $state(false);
	type PendingTemplate = {
		id: string;
		name: string;
		title: string;
		description: string;
		priority: (typeof priorities)[number];
		project: string;
		priorId: string;
		currentTitle: string;
		currentDescription: string;
		currentPriority: (typeof priorities)[number];
	};
	let pendingTemplate: PendingTemplate | null = $state(null);
	let estimateKind = $state('');
	let sizes = $state<{ id: string; label: string }[]>([]);
	let sizeId = $state('');
	let kinds = $state<{ id: string; name: string; icon: string }[]>([]);
	let kindId = $state('');

	// A label made here is on the project from then on, and chosen for this item.
	async function createLabel(name: string): Promise<string | undefined> {
		try {
			const l = await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/labels', { params: { path: { ws: slug, ref: project } }, body: { name, color: '#64748b' } }));
			labels = [...labels, l];
			return l.id;
		} catch (e) {
			toast.error(errorText(e, m.wi_error_save()));
		}
	}

	// Choosing a template starts the form from it. When applying it would replace what was entered, the choice waits in a preview; confirming applies only the template's fields.
	function applyTemplateFields(t: Template) {
		title = t.title;
		description = t.description;
		priority = t.priority;
	}
	function templateOverwrites(t: Template) {
		return (title.trim() !== '' && t.title !== title) || (description.trim() !== '' && t.description !== description) || (priorityChosen && t.priority !== priority);
	}
	function onTemplateChange(id: string) {
		const priorId = templateId;
		if (!id) {
			templateId = '';
			return;
		}
		const t = templates.find((x) => x.id === id);
		if (!t || id === priorId) {
			templateId = priorId;
			return;
		}
		if (templateOverwrites(t)) {
			pendingTemplate = { id: t.id, name: t.name, title: t.title, description: t.description, priority: t.priority, project, priorId, currentTitle: title, currentDescription: description, currentPriority: priority };
			return;
		}
		templateId = id;
		applyTemplateFields(t);
	}
	// The select's own value moved when the person chose; putting the variable back is not always a change it sees, so set it directly.
	function restoreTemplateChoice(id: string) {
		templateId = id;
		tick().then(() => {
			if (templateBox) templateBox.value = id;
			templateBox?.focus();
		});
	}
	function cancelTemplate() {
		const p = pendingTemplate;
		if (!p) return;
		pendingTemplate = null;
		restoreTemplateChoice(p.priorId);
	}
	function confirmTemplate() {
		const p = pendingTemplate;
		if (!p) return;
		pendingTemplate = null;
		const t = templates.find((x) => x.id === p.id);
		// A choice made for another project, or one whose catalog entry changed, is stale and must not land.
		if (p.project !== project || !t || t.title !== p.title || t.description !== p.description || t.priority !== p.priority) {
			restoreTemplateChoice(p.priorId);
			return;
		}
		templateId = t.id;
		applyTemplateFields(t);
		tick().then(() => titleBox?.focus());
	}

	const info = $derived(workspace.projects.find((p) => p.identifier === project));
	const exampleKey = $derived(`${project || 'ALUR'}-12`);

	async function loadOptions(ref: string) {
		states = labels = cycles = modules = [];
		templates = [];
		templateId = '';
		pendingTemplate = null;
		sizes = [];
		sizeId = '';
		kinds = [];
		kindId = '';
		if (!ref) return;
		const p = workspace.projects.find((x) => x.identifier === ref);
		const path = { ws: slug, ref };
		try {
			const [s, l, mem, tpl, wsTpl, est, kd] = await Promise.all([
				ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/states', { params: { path } })),
				ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/labels', { params: { path } })),
				ok(client.GET('/api/v2/workspaces/{ws}/members', { params: { path: { ws: slug } } })).catch(() => ({ items: [] as Member[] })),
				ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/templates', { params: { path } })).catch(() => ({ items: [] as Template[] })),
				ok(client.GET('/api/v2/workspaces/{ws}/templates', { params: { path: { ws: slug }, query: { kind: 'work_item' } } })).catch(() => ({ items: [] })),
				ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/estimate', { params: { path } })).catch(() => ({ kind: '', points: [] as { id: string; label: string }[] })),
				ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/types', { params: { path } })).catch(() => ({ items: [] as { id: string; name: string; icon: string }[] }))
			]);
			if (ref !== project) return; // the person already chose another project
			states = s.items;
			labels = l.items;
			members = mem.items;
			// the workspace's templates come after the project's own; they carry the same fields, so they are used the same way
			const word = (d: Record<string, unknown>, k: string) => (typeof d[k] === 'string' ? (d[k] as string) : '');
			templates = [
				...tpl.items,
				...wsTpl.items.map((t): Template => {
					const d = t.data as Record<string, unknown>;
					const pr = word(d, 'priority');
					return { id: 'ws:' + t.id, name: t.name, title: word(d, 'title'), description: word(d, 'description'), priority: (priorities as readonly string[]).includes(pr) ? (pr as Template['priority']) : 'none', updated_at: t.updated_at };
				})
			];
			estimateKind = est.kind;
			sizes = est.points;
			kinds = kd.items;
			if (!states.some((x) => x.id === stateId)) stateId = states.find((x) => x.is_default)?.id ?? states[0]?.id ?? '';
			if (p?.features?.cycles) cycles = (await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/cycles', { params: { path } }))).items;
			if (p?.features?.modules) modules = (await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/modules', { params: { path } }))).items;
		} catch (e) {
			toast.error(errorText(e, m.cw_error_options()));
		}
	}

	function reset(keepProperties: boolean) {
		title = description = '';
		links = [];
		files = [];
		clearImages();
		imagePickerOpen = false;
		previewing = false;
		pendingTemplate = null;
		errors = {};
		draftId = null;
		if (!keepProperties) {
			priority = 'none';
			priorityChosen = false;
			assignees = [];
			startDate = dueDate = parentKey = cycleId = '';
			labelIds = [];
			moduleIds = [];
		}
	}

	// Opening: on a draft, on the project a person is in, or on the last one used.
	let wasOpen = false;
	$effect(() => {
		const open = newItem.open;
		if (open && !wasOpen) {
			const d = newItem.draft;
			reset(false);
			project = d?.project ?? (newItem.project || lastProject(slug) || workspace.projects[0]?.identifier || '');
			if (!workspace.projects.some((p) => p.identifier === project)) project = workspace.projects[0]?.identifier ?? '';
			if (d) {
				draftId = d.id;
				title = d.title;
				description = d.description;
				const x = d.data as Record<string, unknown>;
				const str = (k: string) => (typeof x[k] === 'string' ? (x[k] as string) : '');
				const arr = (k: string) => (Array.isArray(x[k]) ? (x[k] as unknown[]).filter((v): v is string => typeof v === 'string') : []);
				stateId = str('state_id');
				priority = (priorities as readonly string[]).includes(str('priority')) ? (str('priority') as (typeof priorities)[number]) : 'none';
				priorityChosen = priority !== 'none';
				assignees = arr('assignees');
				startDate = str('start_date');
				dueDate = str('due_date');
				labelIds = arr('label_ids');
				parentKey = str('parent');
				cycleId = str('cycle_id');
				moduleIds = arr('module_ids');
			} else {
				stateId = '';
			}
			loadOptions(project);
			tick().then(() => titleBox?.focus());
		}
		wasOpen = open;
	});
	function changeProject(ref: string) {
		project = ref;
		stateId = '';
		labelIds = [];
		cycleId = '';
		moduleIds = [];
		parentKey = '';
		errors = {};
		loadOptions(ref);
	}

	// Something was started when there are words; properties alone are not worth keeping.
	const dirty = $derived(!!title.trim() || !!storedDescription().trim());

	function data() {
		return { state_id: stateId, priority, assignees, start_date: startDate, due_date: dueDate, label_ids: labelIds, parent: parentKey.trim(), cycle_id: cycleId, module_ids: moduleIds };
	}

	// Closing something that was started keeps it as a draft; closing an empty form keeps nothing.
	async function close(keep = true) {
		if (keep && busy) return;
		pendingTemplate = null;
		if (keep && dirty) {
			try {
				const body = { project: project || undefined, title, description: storedDescription(), data: data() };
				if (draftId) await ok(client.PUT('/api/v2/workspaces/{ws}/drafts/{id}', { params: { path: { ws: slug, id: draftId } }, body }));
				else await ok(client.POST('/api/v2/workspaces/{ws}/drafts', { params: { path: { ws: slug } }, body }));
				toast.success(m.cw_draft_saved());
			} catch (e) {
				toast.error(errorText(e, m.cw_draft_error()));
			}
		}
		clearImages();
		newItem.open = false;
		newItem.draft = null;
		expanded = false;
	}

	async function create(e: Event) {
		e.preventDefault();
		errors = {};
		if (!project) errors.project = m.cw_error_project();
		if (!title.trim()) errors.title = m.cw_error_title();
		let parent: number | undefined;
		if (parentKey.trim()) {
			const k = /^([A-Za-z0-9]{1,10})-(\d+)$/.exec(parentKey.trim());
			if (!k || k[1].toUpperCase() !== project.toUpperCase()) errors.parent = m.cw_error_parent({ key: exampleKey });
			else parent = Number(k[2]);
		}
		if (errors.project || errors.title || errors.parent) {
			if (errors.title) titleBox?.focus();
			return;
		}
		busy = true;
		const path = { ws: slug, ref: project };
		const projectRef = info?.id ?? project;
		try {
			const item = await ok(
				client.POST('/api/v2/workspaces/{ws}/projects/{ref}/work-items', {
					params: { path },
					body: { title: title.trim(), description: storedDescription(), ...(stateId ? { state_id: stateId } : {}), priority, ...(parent ? { parent } : {}), ...(startDate ? { start_date: startDate } : {}), ...(dueDate ? { due_date: dueDate } : {}), ...(assignees.length ? { assignees } : {}), ...(sizeId ? { estimate_point_id: sizeId } : {}), ...(kindId ? { type_id: kindId } : {}) }
				})
			);
			// the rest of what the form chose goes on after the item exists; one that fails does not undo the item
			let partial = false;
			const at = { ...path, seq: item.sequence };
			if (labelIds.length) await ok(client.PUT('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/labels', { params: { path: at }, body: { label_ids: labelIds } })).catch(() => (partial = true));
			if (files.length && (await uploadFiles(at))) partial = true;
			if (images.length && (await saveInlineImages(at, projectRef))) partial = true;
			for (const l of links) await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/links', { params: { path: at }, body: { url: l.url, ...(l.title ? { title: l.title } : {}) } })).catch(() => (partial = true));
			if (cycleId) await ok(client.PUT('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/cycle', { params: { path: at }, body: { cycle_id: cycleId } })).catch(() => (partial = true));
			for (const id of moduleIds) await ok(client.PUT('/api/v2/workspaces/{ws}/projects/{ref}/modules/{id}/work-items/{seq}', { params: { path: { ...at, id } } })).catch(() => (partial = true));
			if (draftId) await client.DELETE('/api/v2/workspaces/{ws}/drafts/{id}', { params: { path: { ws: slug, id: draftId } } }).catch(() => {});
			rememberProject(slug, project);
			const go = () => goto(`/app/${slug}/projects/${project}/work-items?peek=${item.sequence}`, { invalidateAll: true });
			if (partial) toast.error(m.cw_error_extra({ identifier: item.identifier }));
			else toast.success(m.cw_created({ identifier: item.identifier }), { action: { label: m.cw_view(), onClick: go } });
			if (createMore) {
				reset(true);
				await tick();
				titleBox?.focus();
			} else {
				await close(false);
				if (!/\/work-items$/.test(page.url.pathname) || !page.url.pathname.includes(`/projects/${project}/`)) go();
			}
		} catch (err) {
			toast.error(errorText(err, m.cw_error_create()));
		} finally {
			busy = false;
		}
	}

	// The pages the person can link: the project's pages, or the wiki's.
	async function loadPages() {
		try {
			const r = wikiPages || !project
				? await ok(client.GET('/api/v2/workspaces/{ws}/wiki/pages', { params: { path: { ws: slug } } }))
				: await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/pages', { params: { path: { ws: slug, ref: project } } }));
			pageList = r.items.map((p) => ({ id: p.id, title: p.title, project: wikiPages || !project ? null : project }));
		} catch {
			pageList = [];
		}
	}
	function openPages() {
		pageQuery = '';
		pageChosen = [];
		pagesOpen = true;
		void loadPages();
	}
	const shownPages = $derived(pageList.filter((p) => p.title.toLowerCase().includes(pageQuery.trim().toLowerCase())));
	function confirmPages() {
		for (const id of pageChosen) {
			const p = pageList.find((x) => x.id === id);
			if (!p) continue;
			const path = p.project ? `/app/${slug}/projects/${p.project}/pages?page=${p.id}` : `/app/${slug}/wiki?page=${p.id}`;
			const url = location.origin + path;
			if (!links.some((l) => l.url === url)) links = [...links, { url, title: p.title }];
		}
		pagesOpen = false;
	}
	function insertImages(incoming: File[], position?: number) {
		if (busy || !descriptionEditor) return false;
		const used = images.filter(({ src }) => description.includes(src));
		const room = Math.max(0, 10 - files.length - used.length);
		if (incoming.length > room) toast.error(m.cw_file_limit());
		const next = incoming.slice(0, room).map((file) => ({ file, src: URL.createObjectURL(file), alt: linkName(file.name) }));
		if (next.length && descriptionEditor.insertFiles(next.map(({ file, src, alt }) => ({ name: alt, url: src, image: isRaster(file) })), position)) {
			images = [...images, ...next];
			return true;
		}
		for (const image of next) URL.revokeObjectURL(image.src);
		return false;
	}

	function storedDescription(addresses: ReadonlyMap<string, string> = new Map()) {
		return description.replace(/(!?)\[([^\]\n]*)\]\((blob:[^)\s]+)\)/g, (_match, bang, alt, src) => {
			const address = addresses.get(src);
			return address ? `${bang}[${alt}](${address})` : '';
		});
	}

	type ItemPath = { ws: string; ref: string; seq: number };

	// `embed` is true for a file the description links to (the server then removes it when a saved text drops the link), false for the paperclip list.
	async function uploadFile(at: ItemPath, file: File, embed: boolean, ref = at.ref): Promise<FileInfo> {
		const { done } = await putFiles(fileApi({ kind: 'item', ws: at.ws, ref, seq: at.seq }), [file], { embed, room: 1 });
		if (!done[0]) throw new Error('upload');
		return done[0];
	}

	async function saveInlineImages(at: ItemPath, projectId: string) {
		const addresses = new Map<string, string>();
		let failed = false;
		for (const { src, file } of images) {
			if (!description.includes(src)) continue;
			try {
				addresses.set(src, (await uploadFile(at, file, true, projectId)).url);
			} catch {
				failed = true;
			}
		}
		if (addresses.size) {
			await ok(client.PATCH('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}', {
				params: { path: at }, body: { description: storedDescription(addresses) }
			})).catch(() => (failed = true));
		}
		return failed;
	}

	function queueFiles(incoming: File[]) {
		if (busy || !incoming.length) return false;
		const room = Math.max(0, 10 - files.length - images.filter(({ src }) => description.includes(src)).length);
		if (incoming.length > room) toast.error(m.cw_file_limit());
		files = [...files, ...incoming.slice(0, room)];
		return room > 0;
	}

	function pickFiles(e: Event) {
		const input = e.currentTarget as HTMLInputElement;
		queueFiles(Array.from(input.files ?? []));
		input.value = '';
	}
	// The files go to the bucket once the item exists; one that fails does not undo the item.
	async function uploadFiles(at: { ws: string; ref: string; seq: number }): Promise<boolean> {
		let failed = false;
		for (const f of files) {
			try {
				await uploadFile(at, f, false);
			} catch {
				failed = true;
			}
		}
		return failed;
	}

	function addLink(e: Event) {
		e.preventDefault();
		e.stopPropagation();
		const url = linkUrl.trim();
		try {
			const u = new URL(url);
			if (u.protocol !== 'http:' && u.protocol !== 'https:') throw new Error();
		} catch {
			linkError = m.sl_link_bad();
			return;
		}
		links = [...links, { url, title: linkTitle.trim() }];
		linkUrl = linkTitle = linkError = '';
		linkOpen = false;
	}

	const control = 'h-8 w-full rounded-md border border-transparent bg-transparent px-2 text-sm hover:bg-accent focus:border-border';
	const row = 'grid grid-cols-[6.5rem_1fr] items-center gap-2 text-sm';
</script>

<Dialog.Root open={newItem.open} onOpenChange={(v) => !v && close()}>
	<Dialog.Content class="{expanded ? 'sm:max-w-[min(96vw,72rem)]' : 'sm:max-w-4xl'} max-h-[92vh] gap-0 overflow-y-auto p-0" showCloseButton={false}>
		<Dialog.Description class="sr-only">{m.cw_desc_label()}</Dialog.Description>
		<form onsubmit={create} novalidate bind:this={formEl}>
			<div class="flex items-center justify-between px-5 pt-4">
				<Dialog.Title class="text-lg font-semibold">{m.cw_title()}</Dialog.Title>
				<span class="flex gap-1">
					<button type="button" class="grid size-8 place-items-center rounded-md text-muted-foreground hover:bg-accent" aria-label={expanded ? m.cw_collapse() : m.cw_expand()} title={expanded ? m.cw_collapse() : m.cw_expand()} onclick={() => (expanded = !expanded)}>
						{#if expanded}<Minimize2Icon class="size-4" />{:else}<Maximize2Icon class="size-4" />{/if}
					</button>
					<button type="button" class="grid size-8 place-items-center rounded-md text-muted-foreground hover:bg-accent" aria-label={m.cw_close()} onclick={() => close()}><XIcon class="size-4" aria-hidden="true" /></button>
				</span>
			</div>

			<div class="grid gap-5 p-5 md:grid-cols-[1fr_21rem]">
				<div class="min-w-0 space-y-3">
					<div>
						<select class="{control} w-auto min-w-40" aria-label={m.cw_project()} value={project} onchange={(e) => changeProject(e.currentTarget.value)}>
							{#each workspace.projects as p (p.id)}<option value={p.identifier}>{p.name}</option>{/each}
						</select>
						{#if templates.length > 0}
							<select
								class="{control} ml-2 w-auto min-w-40"
								aria-label={m.cw_template()}
								bind:this={templateBox}
								value={templateId}
								onchange={(e) => onTemplateChange(e.currentTarget.value)}
							>
								<option value="">{m.cw_template_none()}</option>
								{#each templates as t (t.id)}<option value={t.id}>{t.name}</option>{/each}
							</select>
						{/if}
						{#if errors.project}<p class="mt-1 text-xs text-destructive" role="alert">{errors.project}</p>{/if}
					</div>
					<div>
						<Input bind:ref={titleBox} class="h-11 border-0 px-0 text-xl font-semibold shadow-none focus-visible:ring-0 md:text-xl" aria-label={m.cw_title_label()} placeholder={m.cw_title_placeholder()} aria-invalid={errors.title ? 'true' : undefined} bind:value={title} />
						{#if errors.title}<p class="text-xs text-destructive" role="alert" data-testid="title-error">{errors.title}</p>{/if}
					</div>
					{#if previewing}
						{#if images.length}<DocumentEditor disabled label={m.cw_desc_label()} value={description} class="min-h-48 md:min-h-64" />
						{:else}<MarkdownView text={description} class="min-h-48 md:min-h-64" />{/if}
					{/if}
					{#if aiOpen}
						<AiCompose {slug} oncancel={() => (aiOpen = false)} onwrite={(text) => { descriptionEditor?.appendMarkdown(text); aiOpen = false; }} />
					{/if}
					<div class="{previewing ? 'hidden' : 'min-h-48 md:min-h-64'}"><DocumentEditor bind:this={descriptionEditor} toolbar compact disabled={busy} class="min-h-40 md:min-h-56" onfiles={insertImages} onpick={(kind) => { if (kind === 'image') imagePickerOpen = true; else fileBox?.click(); }} label={m.cw_desc_label()} placeholder={m.cw_desc_placeholder()} value={description} oninput={(t) => (description = t)} /></div>
					<div class="flex justify-end"><Button type="button" variant="outline" size="xs" aria-pressed={aiOpen} disabled={busy} onclick={() => (aiOpen = !aiOpen)} data-testid="cw-ai"><SparklesIcon class="size-3.5" aria-hidden="true" />{m.ai_compose_button()}</Button></div>
					<ImagePlaceholder bind:open={imagePickerOpen} disabled={busy} onfile={async (file) => insertImages([file])} />
					<div class="flex flex-wrap items-center gap-1 rounded-lg border p-1 text-sm" role="toolbar" aria-label={m.sl_menu()}>
						<button type="button" class="flex h-8 items-center gap-1.5 rounded-md px-2.5 hover:bg-accent" onclick={() => { parentBox?.focus(); }}><SubItemIcon class="size-4" aria-hidden="true" />{m.sl_sub()}</button>
						<span class="mx-1 h-5 w-px bg-border" aria-hidden="true"></span>
						<button type="button" class="grid size-8 place-items-center rounded-md hover:bg-accent" aria-label={m.sl_link()} title={m.sl_link()} onclick={() => (linkOpen = true)}><LinkIcon class="size-4" /></button>
						<button type="button" class="grid size-8 place-items-center rounded-md hover:bg-accent" aria-label={m.cw_attach()} title={m.cw_attach()} onclick={() => fileBox?.click()}><PaperclipIcon class="size-4" /></button>
						<button type="button" class="grid size-8 place-items-center rounded-md hover:bg-accent" aria-label={m.cw_pages()} title={m.cw_pages()} onclick={openPages}><FileTextIcon class="size-4" /></button>
						<button type="button" class="ml-auto flex h-8 items-center rounded-md px-2.5 text-xs hover:bg-accent {previewing ? 'bg-accent font-medium' : ''}" aria-pressed={previewing} onclick={() => (previewing = !previewing)}>{previewing ? m.tb_edit() : m.tb_preview()}</button>
						<input bind:this={fileBox} type="file" multiple class="hidden" tabindex="-1" aria-hidden="true" onchange={pickFiles} />
					</div>
					{#if files.length}
						<ul class="flex flex-wrap gap-2 text-xs" data-testid="cw-files">
							{#each files as f (f)}
								<li class="flex items-center gap-1 rounded-md border py-0.5 pl-2 pr-1">{f.name}<button type="button" class="grid size-4 place-items-center rounded hover:bg-foreground/[.08]" aria-label={m.cw_remove_file({ name: f.name })} onclick={() => (files = files.filter((x) => x !== f))}><XIcon class="size-3.5" aria-hidden="true" /></button></li>
							{/each}
						</ul>
					{/if}
					{#if links.length}
						<ul class="flex flex-wrap gap-2 text-xs" data-testid="cw-links">
							{#each links as l (l.url)}
								<li class="flex items-center gap-1 rounded-md border py-0.5 pl-2 pr-1">{l.title || l.url}<button type="button" class="grid size-4 place-items-center rounded hover:bg-foreground/[.08]" aria-label={m.sl_remove_link({ title: l.title || l.url })} onclick={() => (links = links.filter((x) => x !== l))}><XIcon class="size-3.5" aria-hidden="true" /></button></li>
							{/each}
						</ul>
					{/if}
				</div>

				<section class="space-y-3 rounded-xl border bg-muted/30 p-4" aria-labelledby="cw-props">
					<h3 id="cw-props" class="text-sm font-medium">{m.cw_properties()}</h3>
					<div class={row}>
						<span class="text-muted-foreground"><CircleDotIcon class="mr-2 inline size-4 align-text-bottom" aria-hidden="true" />{m.cw_state()}</span>
						<PillPicker label={m.cw_state()} options={states.map((s) => ({ value: s.id, label: s.name, color: s.color || '#a1a1aa' }))} bind:value={stateId} />
					</div>
					<div class={row}>
						<span class="text-muted-foreground"><PriorityIcon priority="medium" class="mr-2 inline size-4 align-text-bottom text-muted-foreground" />{m.cw_priority()}</span>
						<PillPicker
							label={m.cw_priority()}
							options={priorities.map((p) => ({ value: p, label: priorityLabel[p], priority: p }))}
							bind:value={priority}
							onchange={(v) => { priority = v as (typeof priorities)[number]; priorityChosen = true; }}
						/>
					</div>
					{#if kinds.length}
						<div class={row}>
							<label for="cw-type" class="text-muted-foreground"><ShapesIcon class="mr-2 inline size-4 align-text-bottom" aria-hidden="true" />{m.type_label()}</label>
							<select id="cw-type" class={control} bind:value={kindId}><option value="">{m.type_none()}</option>{#each kinds as k (k.id)}<option value={k.id}>{k.icon} {k.name}</option>{/each}</select>
						</div>
					{/if}
					{#if estimateKind}
						<div class={row}>
							<label for="cw-estimate" class="text-muted-foreground"><RulerIcon class="mr-2 inline size-4 align-text-bottom" aria-hidden="true" />{m.est_label()}</label>
							<select id="cw-estimate" class={control} bind:value={sizeId}><option value="">{m.est_none()}</option>{#each sizes as z (z.id)}<option value={z.id}>{z.label}</option>{/each}</select>
						</div>
					{/if}
					<div class={row}>
						<span class="text-muted-foreground"><UsersIcon class="mr-2 inline size-4 align-text-bottom" aria-hidden="true" />{m.cw_assignees()}</span>
						<MemberPick label={m.cw_assignees()} placeholder={m.cw_assign()} searchLabel={m.wi_search_members()} options={members.map((p) => ({ id: p.user_id, label: p.name || p.email }))} selected={assignees} onchange={(ids) => (assignees = ids)} class="w-full justify-start px-2" />
					</div>
					<div class={row}>
						<label for="cw-start" class="text-muted-foreground"><CalendarClockIcon class="mr-2 inline size-4 align-text-bottom" aria-hidden="true" />{m.cw_start()}</label>
						<DateField id="cw-start" label={m.cw_start()} placeholder={m.cw_add_start()} value={startDate} onpick={(v) => (startDate = v)} />
					</div>
					<div class={row}>
						<label for="cw-due" class="text-muted-foreground"><CalendarIcon class="mr-2 inline size-4 align-text-bottom" aria-hidden="true" />{m.cw_due()}</label>
						<DateField id="cw-due" label={m.cw_due()} placeholder={m.cw_add_due()} value={dueDate} onpick={(v) => (dueDate = v)} />
					</div>
					<div class="{row} items-start">
						<span class="pt-1.5 text-muted-foreground"><TagIcon class="mr-2 inline size-4 align-text-bottom" aria-hidden="true" />{m.cw_labels()}</span>
						<LabelPick field label={m.cw_labels()} placeholder={m.cw_add_labels()} searchLabel={m.wi_search_labels()} options={labels.map((l) => ({ id: l.id, label: l.name, color: l.color }))} selected={labelIds} onchange={(ids) => (labelIds = ids)} oncreate={createLabel} />
					</div>
					<div class={row}>
						<label for="cw-parent" class="text-muted-foreground"><NetworkIcon class="mr-2 inline size-4 align-text-bottom" aria-hidden="true" />{m.cw_parent()}</label>
						<div>
							<input id="cw-parent" bind:this={parentBox} class={control} placeholder={m.cw_parent_placeholder({ key: exampleKey })} aria-invalid={errors.parent ? 'true' : undefined} bind:value={parentKey} />
							{#if errors.parent}<p class="mt-1 text-xs text-destructive" role="alert">{errors.parent}</p>{/if}
						</div>
					</div>
					{#if info?.features?.cycles}
						<div class={row}>
							<span class="text-muted-foreground"><RepeatIcon class="mr-2 inline size-4 align-text-bottom" aria-hidden="true" />{m.cw_cycle()}</span>
							<PillPicker label={m.cw_cycle()} options={[{ value: '', label: m.cw_add_cycle() }, ...cycles.map((c) => ({ value: c.id, label: c.name }))]} bind:value={cycleId} />
						</div>
					{/if}
					{#if info?.features?.modules}
						<div class="{row} items-start">
							<span class="pt-1.5 text-muted-foreground"><BoxesIcon class="mr-2 inline size-4 align-text-bottom" aria-hidden="true" />{m.cw_module()}</span>
							<MultiPick options={modules.map((x) => ({ id: x.id, label: x.name }))} bind:selected={moduleIds} label={m.cw_module()} placeholder={m.cw_add_module()} removeLabel={(n) => m.cw_remove({ name: n })} />
						</div>
					{/if}
				</section>
			</div>

			<div class="flex items-center justify-between gap-3 border-t px-5 py-3">
				<label class="flex items-center gap-2 text-xs text-muted-foreground"><input type="checkbox" class="size-4" bind:checked={createMore} /> {m.cw_create_more()}</label>
				<span class="flex gap-2">
					<Button type="button" variant="outline" onclick={() => close()}>{m.cw_cancel()}</Button>
					<Button type="submit" disabled={busy} aria-busy={busy}>{m.cw_create()}</Button>
				</span>
			</div>
		</form>
	</Dialog.Content>
</Dialog.Root>

<Dialog.Root bind:open={linkOpen}>
	<Dialog.Content class="max-w-lg">
		<Dialog.Title>{m.sl_link()}</Dialog.Title>
		<Dialog.Description class="sr-only">{m.sl_link()}</Dialog.Description>
		<form class="space-y-3 text-sm" onsubmit={addLink} novalidate>
			<label class="flex flex-col gap-1"><span class="font-medium">{m.sl_link_url()}<span class="text-destructive"> *</span></span>
				<input class="h-10 rounded-md border bg-background px-3" bind:value={linkUrl} placeholder={m.sl_link_url_placeholder()} aria-invalid={linkError ? 'true' : undefined} /></label>
			<label class="flex flex-col gap-1"><span class="font-medium">{m.sl_link_title()}</span>
				<input class="h-10 rounded-md border bg-background px-3" bind:value={linkTitle} placeholder={m.sl_link_title_placeholder()} /><span class="text-xs text-muted-foreground">{m.sl_link_optional()}</span></label>
			{#if linkError}<p role="alert" class="text-destructive">{linkError}</p>{/if}
			<div class="flex justify-end gap-2"><Button type="button" variant="outline" onclick={() => (linkOpen = false)}>{m.cw_cancel()}</Button><Button type="submit">{m.sl_link()}</Button></div>
		</form>
	</Dialog.Content>
</Dialog.Root>

<Dialog.Root bind:open={pagesOpen}>
	<Dialog.Content class="max-w-xl gap-0 p-0">
		<Dialog.Title class="sr-only">{m.cw_pages_title()}</Dialog.Title>
		<Dialog.Description class="sr-only">{m.cw_pages_title()}</Dialog.Description>
		<div class="flex items-center gap-3 border-b px-4 py-3">
			<input class="h-9 min-w-0 flex-1 bg-transparent text-sm outline-none" placeholder={m.cw_pages_search()} aria-label={m.cw_pages_search()} bind:value={pageQuery} />
			<label class="flex items-center gap-2 text-xs text-muted-foreground"><input type="checkbox" role="switch" bind:checked={wikiPages} onchange={loadPages} />{m.cw_pages_wiki()}</label>
		</div>
		<ul class="max-h-72 min-h-40 overflow-y-auto p-1" data-testid="cw-pages">
			{#each shownPages as p (p.id)}
				<li><label class="flex cursor-pointer items-center gap-3 rounded-md px-3 py-2 text-sm hover:bg-accent"><input type="checkbox" value={p.id} bind:group={pageChosen} /><FileTextIcon class="size-4 text-muted-foreground" />{p.title}</label></li>
			{:else}
				<li class="px-3 py-6 text-center text-sm text-muted-foreground">{m.cw_pages_none()}</li>
			{/each}
		</ul>
		<div class="flex items-center justify-between border-t px-4 py-3 text-sm">
			<span class="text-muted-foreground">{m.cw_pages_selected({ count: pageChosen.length })}</span>
			<span class="flex gap-2"><Button type="button" variant="outline" onclick={() => (pagesOpen = false)}>{m.cw_cancel()}</Button><Button type="button" disabled={pageChosen.length === 0} onclick={confirmPages}>{m.cw_pages_confirm()}</Button></span>
		</div>
	</Dialog.Content>
</Dialog.Root>

<Dialog.Root open={pendingTemplate !== null} onOpenChange={(v) => !v && cancelTemplate()}>
	<Dialog.Content class="max-w-lg" data-testid="cw-template-preview">
		{#if pendingTemplate}
			<Dialog.Title>{m.cw_template_preview_title({ name: pendingTemplate.name })}</Dialog.Title>
			<Dialog.Description>{m.cw_template_preview_desc()}</Dialog.Description>
			<div class="space-y-4 text-sm">
				{#if pendingTemplate.title !== pendingTemplate.currentTitle}
					<div>
						<p class="font-medium">{m.cw_title_label()}</p>
						<p class="mt-1"><span class="text-muted-foreground">{m.cw_template_current()}:</span> {pendingTemplate.currentTitle || m.cw_template_empty()}</p>
						<p class="mt-1"><span class="text-muted-foreground">{m.cw_template_new()}:</span> {pendingTemplate.title || m.cw_template_empty()}</p>
					</div>
				{/if}
				{#if pendingTemplate.description !== pendingTemplate.currentDescription}
					<div>
						<p class="font-medium">{m.cw_desc_label()}</p>
						<p class="mt-1 text-muted-foreground">{m.cw_template_current()}</p>
						<div class="mt-1 max-h-40 overflow-y-auto rounded-md border p-2"><MarkdownView text={pendingTemplate.currentDescription} /></div>
						<p class="mt-2 text-muted-foreground">{m.cw_template_new()}</p>
						<div class="mt-1 max-h-40 overflow-y-auto rounded-md border p-2"><MarkdownView text={pendingTemplate.description} /></div>
					</div>
				{/if}
				{#if pendingTemplate.priority !== pendingTemplate.currentPriority}
					<div>
						<p class="font-medium">{m.cw_priority()}</p>
						<p class="mt-1"><span class="text-muted-foreground">{m.cw_template_current()}:</span> {priorityLabel[pendingTemplate.currentPriority]}</p>
						<p class="mt-1"><span class="text-muted-foreground">{m.cw_template_new()}:</span> {priorityLabel[pendingTemplate.priority]}</p>
					</div>
				{/if}
			</div>
			<div class="flex justify-end gap-2">
				<Button type="button" variant="outline" onclick={cancelTemplate}>{m.cw_cancel()}</Button>
				<Button type="button" onclick={confirmTemplate}>{m.cw_template_apply()}</Button>
			</div>
		{/if}
	</Dialog.Content>
</Dialog.Root>
