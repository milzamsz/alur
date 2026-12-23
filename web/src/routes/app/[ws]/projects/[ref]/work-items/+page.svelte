<script lang="ts">
	import { tick } from 'svelte';
	import { m } from '#lib/paraglide/messages.js';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { errorText } from '#lib/errors';
	import { confirmDialog } from '#lib/confirm.svelte';
	import { ApiError, client, ok } from '#lib/api';
	import { formatDate, isOverdue, priorityClass, priorityLabel } from '#lib/priority';
	import { visit } from '#lib/recents';
	import { priorities, type Cycle, type Project, type State, type WorkItem, type WorkItemUpdate } from '#lib/types';
	import { workspace } from '#lib/workspace.svelte';
	import { session } from '#lib/session.svelte';
	import { debounced, onLive } from '#lib/live.svelte';
	import ViewsBar from '#lib/views/views-bar.svelte';
	import { matches, readFilters } from '#lib/views/filters';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu';
	import StateColorPicker from '#lib/work-items/state-color-picker.svelte';
	import { defaultStateColor } from '#lib/work-items/state-colors';
	import * as Popover from '#lib/components/ui/popover';
	import CalendarIcon from '@lucide/svelte/icons/calendar';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import PriorityIcon from '#lib/priority-icon.svelte';
	import UserIcon from '@lucide/svelte/icons/user-round';
	import XIcon from '@lucide/svelte/icons/x';
	import ListIcon from '@lucide/svelte/icons/list';
	import KanbanIcon from '@lucide/svelte/icons/square-kanban';
	import TableIcon from '@lucide/svelte/icons/table-2';
	import CalendarDaysIcon from '@lucide/svelte/icons/calendar-days';
	import GanttIcon from '@lucide/svelte/icons/chart-gantt';
	import CalendarView from '#lib/views/calendar.svelte';
	import TimelineView from '#lib/views/timeline.svelte';
	import ItemExtras from '#lib/work-items/item-extras.svelte';
	import SubProgress from '#lib/work-items/sub-progress.svelte';
	import CriteriaProgress from '#lib/work-items/criteria-progress.svelte';
	import BlockedFlag from '#lib/work-items/blocked-flag.svelte';
	import ItemCriteria from '#lib/work-items/item-criteria.svelte';
	import ItemPeople from '#lib/work-items/item-people.svelte';
	import ItemFiles from '#lib/work-items/item-files.svelte';
	import ItemFollow from '#lib/work-items/item-follow.svelte';
	import StarButton from '#lib/shell/star-button.svelte';
	import ReactionBar from '#lib/work-items/reaction-bar.svelte';
	import ItemEngage from '#lib/work-items/item-engage.svelte';
	import ItemPages from '#lib/work-items/item-pages.svelte';
	import ItemTime from '#lib/work-items/item-time.svelte';
	import DocumentEditor from '#lib/editor/document-editor.svelte';
	import { fileStore } from '#lib/files/store.svelte';
	import UploadProgress from '#lib/files/upload-progress.svelte';
	import { isRaster } from '#lib/files/kind';
	import MarkdownView from '#lib/markdown-view.svelte';
	import ItemPrs from '#lib/work-items/item-prs.svelte';
	import ItemAi from '#lib/work-items/item-ai.svelte';
	import { initials } from '#lib/people';
	import { loadMembers, members, personName } from '#lib/members.svelte';
	import { Skeleton } from '#lib/components/ui/skeleton';
	import DatePicker from '#lib/pickers/date-picker.svelte';
	import { IsMobile } from '#lib/hooks/is-mobile.svelte.js';
	import LayersIcon from '@lucide/svelte/icons/layers';
	import SearchIcon from '@lucide/svelte/icons/search';
	import SparklesIcon from '@lucide/svelte/icons/sparkles';
	import AiCompose from '#lib/slash/ai-compose.svelte';
	import type { components } from '#lib/api/schema';
	import PillPicker from '#lib/pickers/pill-picker.svelte';
	import MemberPick from '#lib/pickers/member-pick.svelte';
	import LabelPick from '#lib/pickers/label-pick.svelte';
	import PagesMenu from '#lib/work-items/pages-menu.svelte';
	import GripIcon from '@lucide/svelte/icons/grip-vertical';
	import MoreIcon from '@lucide/svelte/icons/ellipsis';
	import LinkIcon from '@lucide/svelte/icons/link-2';
	import PanelRightIcon from '@lucide/svelte/icons/panel-right';
	import MaximizeIcon from '@lucide/svelte/icons/maximize-2';
	import MinimizeIcon from '@lucide/svelte/icons/minimize-2';
	import SquareIcon from '@lucide/svelte/icons/app-window';
	import SlidersIcon from '@lucide/svelte/icons/sliders-horizontal';
	import ChevronIcon from '@lucide/svelte/icons/chevron-right';
	import { toast } from 'svelte-sonner';
	import { openNewItem } from '#lib/new-item.svelte';
	import FunnelIcon from '@lucide/svelte/icons/funnel';
	import ExternalLinkIcon from '@lucide/svelte/icons/external-link';
	import DownloadIcon from '@lucide/svelte/icons/upload';

	const slug = $derived(page.params.ws ?? '');
	const ref = $derived(page.params.ref ?? '');
	const base = $derived(`/workspaces/${slug}/projects/${ref}`);
	const project = $derived(workspace.projects.find((p: Project) => p.identifier === ref.toUpperCase()));
	const peekSeq = $derived(Number(page.url.searchParams.get('peek')) || 0);

	let states = $state<State[]>([]);
	let stateOrderAccess = $state<{ route: string; projectAdmin: boolean }>();
	let cycles = $state<Cycle[]>([]);
	let items = $state<WorkItem[]>([]);
	// The project's estimate scale, when it has one: the sizes an item can be given.
	let estimate = $state<{ kind: string; points: { id: string; label: string; value: number }[] }>({ kind: '', points: [] });
	let types = $state<{ id: string; name: string; icon: string }[]>([]);
	const typeOf = (id: string | null) => types.find((t) => t.id === id);
	const sizeLabel = (id: string | null) => estimate.points.find((p) => p.id === id)?.label ?? '';
	let loading = $state(true);
	let failed = $state('');
	// the page follows the list's cursor, up to a limit; past it the view says it shows only the newest items
	let capped = $state(false);
	const pageSize = 200;
	const maxPages = 10;

	async function loadItems(): Promise<{ all: WorkItem[]; more: boolean }> {
		const all: WorkItem[] = [];
		let cursor: string | undefined;
		for (let n = 0; n < maxPages; n++) {
			const r = await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/work-items', { params: { path: { ws: slug, ref }, query: { limit: pageSize, cursor } } }));
			all.push(...r.items);
			cursor = r.next_cursor;
			if (!cursor) return { all, more: false };
		}
		return { all, more: true };
	}
	const layouts = ['list', 'board', 'table', 'calendar', 'timeline'] as const;
	// A link that names a layout wins; otherwise the project's own default decides.
	const defaultLayout = $derived(layouts.find((l) => l === project?.default_layout) ?? 'list');
	const layout = $derived(layouts.find((l) => l === page.url.searchParams.get('layout')) ?? defaultLayout);
	let dragging = $state<string | null>(null);
	let dragOver = $state<string | null>(null);
	let adding = $state<string | null>(null);
	let draft = $state('');

	async function load() {
		loading = true;
		failed = '';
		try {
			const route = base;
			const [s, i, details] = await Promise.all([
				ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/states', { params: { path: { ws: slug, ref } } })),
				loadItems(),
				ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}', { params: { path: { ws: slug, ref } } })).catch(() => null)
			]);
			if (base === route) stateOrderAccess = { route, projectAdmin: details?.role === 'admin' };
			states = s.items;
			items = i.all;
			capped = i.more;
			estimate = await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/estimate', { params: { path: { ws: slug, ref } } })).catch(() => ({ kind: '', points: [] }));
			types = (await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/types', { params: { path: { ws: slug, ref } } })).catch(() => ({ items: [] }))).items;
			cycles = project?.features?.cycles ? (await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/cycles', { params: { path: { ws: slug, ref } } }))).items : [];
		} catch (e) {
			failed = e instanceof ApiError && e.status === 404 ? m.wi_error_not_found() : m.wi_error_load();
		} finally {
			loading = false;
		}
	}
	$effect(() => {
		void base;
		load();
	});

	// Someone changed something: look again without the loading state, so the list does not flash. A burst of
	// events makes one request. Content never comes through the stream, so what is shown is what the API allows.
	// A refresh that arrives while a change of this person is on its way would put the old value back for a moment (or
	// for good, if the answer comes first). It waits until the change is saved.
	let inflight = 0;
	let stale = false;
	let stateVersion = 0;
	async function refresh() {
		if (inflight > 0) {
			stale = true;
			return;
		}
		try {
			const version = stateVersion;
			const [s, i] = await Promise.all([ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/states', { params: { path: { ws: slug, ref } } })), loadItems()]);
			if (version === stateVersion) states = s.items;
			items = i.all;
			capped = i.more;
		} catch {
			// the next event, or a reload, tries again
		}
	}
	const refreshSoon = debounced(refresh);
	$effect(() =>
		onLive((e) => {
			if (/^(work_item|comment|cycle|state|project)\./.test(e.type) || e.type === 'resync') refreshSoon();
		})
	);

	const filters = $derived(readFilters(page.url.searchParams));
	const shown = $derived(items.filter((i) => matches(i, filters, session.me?.id ?? '')));

	// A long table draws only the rows that are on screen, and a little more above and below. Every row is the same
	// height, so the rows that are not drawn are stood in for by two spacers and the scrollbar stays true. A short table
	// is drawn whole.
	const ROW = 40;
	const WINDOW_FROM = 100;
	const OVERSCAN = 10;
	let scrollTop = $state(0);
	let viewport = $state(800);
	const windowed = $derived(shown.length > WINDOW_FROM);
	const first = $derived(windowed ? Math.max(0, Math.floor(scrollTop / ROW) - OVERSCAN) : 0);
	const last = $derived(windowed ? Math.min(shown.length, Math.ceil((scrollTop + viewport) / ROW) + OVERSCAN) : shown.length);
	const rows = $derived(shown.slice(first, last));

	// The grouped list does the same, group by group: every item row is 48 px, a group heading 36 and its add button 36,
	// so where each group starts is known without measuring.
	const LIST_ROW = 48;
	const LIST_HEAD = 36;
	const LIST_FOOT = 36;
	let listScroll = $state(0);
	let listView = $state(800);
	const listWindow = $derived.by(() => {
		const out = new Map<string, { from: number; to: number }>();
		const whole = shown.length <= WINDOW_FROM;
		let top = 0;
		for (const g of groups) {
			const start = top + LIST_HEAD;
			const n = g.items.length;
			const from = whole ? 0 : Math.min(n, Math.max(0, Math.floor((listScroll - start) / LIST_ROW) - OVERSCAN));
			const to = whole ? n : Math.min(n, Math.max(from, Math.ceil((listScroll + listView - start) / LIST_ROW) + OVERSCAN));
			out.set(g.id, { from, to });
			top = start + n * LIST_ROW + LIST_FOOT;
		}
		return out;
	});
	const boardGroups = $derived(states.map((s) => ({ state: s, items: shown.filter((i) => i.state_id === s.id) })));
	const collapsedKey = $derived(`alur.board.collapsed:${slug}:${ref}`);
	let collapsedIds = $derived(stored<string[]>(collapsedKey, []));
	function toggleColumn(id: string) {
		collapsedIds = states.filter((s) => collapsedIds.includes(s.id) !== (s.id === id)).map((s) => s.id);
		try {
			localStorage.setItem(collapsedKey, JSON.stringify(collapsedIds));
		} catch {
			// kept for this visit only
		}
	}

	// How the list is grouped and ordered is the person's choice, kept in this browser. The board always has a column per state.
	type Grouping = { by: 'state' | 'priority' | 'none'; order: 'default' | 'priority' | 'due' | 'title' };
	const groupingKey = 'alur.grouping';
	let grouping = $state<Grouping>(stored(groupingKey, { by: 'state', order: 'default' }));
	function setGrouping(g: Partial<Grouping>) {
		grouping = { ...grouping, ...g };
		try {
			localStorage.setItem(groupingKey, JSON.stringify(grouping));
		} catch {
			// kept for this visit only
		}
	}
	const rank = (p: string) => priorities.indexOf(p as (typeof priorities)[number]);
	const ordered = $derived.by(() => {
		const by = grouping.order;
		if (by === 'default') return shown;
		const cmp: Record<string, (a: WorkItem, b: WorkItem) => number> = {
			priority: (a, b) => rank(a.priority) - rank(b.priority),
			due: (a, b) => (a.due_date ?? '9999') .localeCompare(b.due_date ?? '9999'),
			title: (a, b) => a.title.localeCompare(b.title)
		};
		return [...shown].sort(cmp[by]);
	});
	type Group = { id: string; name: string; color: string; state?: State; priority?: WorkItem['priority']; items: WorkItem[] };
	const groups = $derived.by((): Group[] => {
		if (grouping.by === 'priority') return priorities.map((p) => ({ id: p, name: priorityLabel[p], color: '', priority: p, items: ordered.filter((i) => i.priority === p) }));
		if (grouping.by === 'none') return [{ id: 'all', name: m.disp_group_none(), color: '', items: ordered }];
		return states.map((s) => ({ id: s.id, name: s.name, color: s.color || '', state: s, items: ordered.filter((i) => i.state_id === s.id) }));
	});
	function dropOn(g: Group) {
		if (g.state) return drop(g.state.id);
		const item = items.find((i) => i.id === dragging);
		dragging = dragOver = null;
		if (item && g.priority && item.priority !== g.priority) update(item, { priority: g.priority });
	}
	// An item past the capped list can still be named by a deep link (?peek=N). It is read on its
	// own (active_only, so an archived or trashed one stays unavailable) and kept apart from the
	// loaded list — never merged into items, counts, grouping or selection.
	let offList: WorkItem | null = $state(null);
	let offListSeq = $state(0);
	let peekLoading = $state(false);
	let peekUnavailable = $state(false);
	const peeked = $derived(items.find((i) => i.sequence === peekSeq) ?? (offList && offListSeq === peekSeq ? offList : undefined));
	// opening an item is remembered, so Home can offer it again
	$effect(() => {
		if (peeked) visit(slug, 'work_item', peeked.id);
	});
	// One read per (workspace, project, sequence) while that peek stays named; the token drops a
	// late answer when the peek was cleared or changed, or the project switched, meanwhile.
	let peekFetchKey = '';
	let peekFetchToken = 0;
	$effect(() => {
		const seq = peekSeq;
		const ws = slug;
		const pr = ref;
		if (!seq) {
			peekFetchKey = '';
			peekFetchToken++;
			peekLoading = false;
			peekUnavailable = false;
			if (offList) offList = null;
			return;
		}
		if (loading) return; // the list may still deliver the item; reading it twice helps nobody
		if (items.some((i) => i.sequence === seq)) {
			peekFetchKey = '';
			peekUnavailable = false;
			peekLoading = false;
			if (offList) offList = null;
			return;
		}
		const key = `${ws}/${pr}/${seq}`;
		if (peekFetchKey === key) return;
		peekFetchKey = key;
		const token = ++peekFetchToken;
		peekLoading = true;
		peekUnavailable = false;
		offList = null;
		void (async () => {
			try {
				const r = await ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}', { params: { path: { ws, ref: pr, seq }, query: { active_only: true } } }));
				if (token !== peekFetchToken || slug !== ws || ref !== pr || page.url.searchParams.get('peek') !== String(seq)) return;
				// A moved item still resolves through its old number but belongs to another
				// project now, which its identifier says; the page asked for this project.
				if (r.sequence !== seq || r.identifier !== `${pr.toUpperCase()}-${seq}`) {
					peekUnavailable = true;
					return;
				}
				offList = r as WorkItem;
				offListSeq = seq;
			} catch {
				if (token === peekFetchToken) peekUnavailable = true;
			} finally {
				if (token === peekFetchToken) peekLoading = false;
			}
		})();
	});
	const canEdit = $derived(project?.role !== 'viewer' && project?.role !== 'commenter');

	// Which chips each list row shows, and how an opened item is shown. Both are the person's own, kept in this browser.
	type Shown = { state: boolean; priority: boolean; due: boolean; assignees: boolean; estimate: boolean };
	const shownKey = 'alur.display';
	const modeKey = 'alur.peek';
	function stored<T>(key: string, fallback: T): T {
		try {
			const v = localStorage.getItem(key);
			if (!v) return fallback;
			const value = JSON.parse(v);
			if (Array.isArray(fallback)) return Array.isArray(value) ? (value as T) : fallback;
			return { ...(typeof fallback === 'object' ? fallback : {}), ...value };
		} catch {
			return fallback;
		}
	}
	let display = $state<Shown>(stored(shownKey, { state: true, priority: true, due: true, assignees: true, estimate: true }));
	let peekMode = $state<'side' | 'center' | 'full'>(((): 'side' | 'center' | 'full' => {
		try {
			const v = localStorage.getItem(modeKey);
			return v === 'center' || v === 'full' ? v : 'side';
		} catch {
			return 'side';
		}
	})());
	let filtersOpen = $state(true);
	let descPreview = $state(false);
	const href = $derived(`/app/${slug}/projects/${ref}/work-items`);
	async function copyLink() {
		try {
			await navigator.clipboard.writeText(location.origin + page.url.pathname + page.url.search);
			toast.success(m.hd_copied());
		} catch {
			toast.error(m.hd_copy_link());
		}
	}
	function setDisplay(k: keyof Shown) {
		display = { ...display, [k]: !display[k] };
		try {
			localStorage.setItem(shownKey, JSON.stringify(display));
		} catch {
			// kept for this visit only
		}
	}
	function setMode(v: 'side' | 'center' | 'full') {
		peekMode = v;
		try {
			localStorage.setItem(modeKey, v);
		} catch {
			// kept for this visit only
		}
	}
	// With the side panel open the list is narrow: the chips that matter least give way, so the title keeps its room.
	const compact = $derived(!!peeked && peekMode === 'side');
	let propsOpen = $state(true);
	// A centered or full item has room for a properties sidebar, as the new work item form has; a side panel and a phone stay one column.
	const mobile = new IsMobile();
	const split = $derived(peekMode !== 'side' && !mobile.current);

	// "Insert from template", as in a page: the project's templates and the workspace's, added to the end of the description.
	type ItemTemplate = { id: string; name: string; description: string };
	let itemTemplates = $state<ItemTemplate[]>([]);
	let templateOpen = $state(false);
	let templateQuery = $state('');
	const shownTemplates = $derived(itemTemplates.filter((t) => t.name.toLowerCase().includes(templateQuery.trim().toLowerCase())));
	let aiOpen = $state(false);
	let peekEditor = $state<{ appendMarkdown: (markdown: string) => void; insertFiles: (items: { name: string; url: string; image?: boolean }[], position?: number) => boolean }>();
	// The files of the open item: what the editor drops, the Files list and the comments all use this one list.
	const peekFiles = $derived(peeked ? fileStore({ kind: 'item', ws: slug, ref, seq: peeked.sequence }) : null);
	async function dropIntoDescription(list: File[], position?: number) {
		const id = peeked?.id;
		const done = await peekFiles?.upload(list, true);
		if (done?.length && peeked?.id === id) peekEditor?.insertFiles(done.map((f) => ({ name: f.name, url: f.url, image: isRaster({ name: f.name, type: f.type }) })), position);
	}
	function loadItemTemplates() {
		const path = { ws: slug, ref };
		const word = (d: Record<string, unknown>, k: string) => (typeof d[k] === 'string' ? (d[k] as string) : '');
		Promise.all([
			ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/templates', { params: { path } })).catch(() => ({ items: [] as components['schemas']['Template'][] })),
			ok(client.GET('/api/v2/workspaces/{ws}/templates', { params: { path: { ws: slug }, query: { kind: 'work_item' } } })).catch(() => ({ items: [] as components['schemas']['WorkspaceTemplate'][] }))
		]).then(([project, workspace]) => {
			itemTemplates = [
				...project.items.map((t) => ({ id: t.id, name: t.name, description: t.description ?? '' })),
				...workspace.items.map((t) => ({ id: 'ws:' + t.id, name: t.name, description: word(t.data as Record<string, unknown>, 'description') }))
			].filter((t) => t.description.trim());
		});
	}
	function insertItemTemplate(template: ItemTemplate) {
		peekEditor?.appendMarkdown(template.description);
		descPreview = false;
	}
	// The choices of a pill: a signal for each priority, and the people whose names are known in this workspace.
	const priorityOptions = priorities.map((p) => ({ value: p, label: priorityLabel[p], priority: p }));
	const memberOptions = $derived(Object.entries(members.byId).map(([id, person]) => ({ id, label: person.name || person.email })).sort((a, b) => a.label.localeCompare(b.label)));
	$effect(() => void loadMembers(slug));
	// The project's labels, so a card can show its items' labels by name and colour.
	let projectLabels = $state<components['schemas']['Label'][]>([]);
	$effect(() => {
		ok(client.GET('/api/v2/workspaces/{ws}/projects/{ref}/labels', { params: { path: { ws: slug, ref } } }))
			.then((r) => (projectLabels = r.items))
			.catch(() => (projectLabels = []));
	});
	const labelOptions = $derived(projectLabels.map((l) => ({ id: l.id, label: l.name, color: l.color })));
	// Applies a changed item where it lives: in the loaded list, and in the off-list peek copy
	// when the item was read on its own. The off-list copy never enters the list itself.
	function patchItem(item: WorkItem, next: WorkItem) {
		items = items.map((i) => (i.id === item.id ? next : i));
		if (offList?.id === item.id) offList = next;
	}
	// Replaces an item's labels; the card shows the change at once and goes back if the server refuses.
	async function setLabels(item: WorkItem, label_ids: string[]) {
		const before = items;
		const beforeOffList = offList;
		patchItem(item, { ...item, label_ids } as WorkItem);
		try {
			const saved = await ok(client.PUT('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/labels', { params: { path: { ws: slug, ref, seq: item.sequence } }, body: { label_ids } }));
			patchItem(item, { ...item, label_ids: saved.label_ids } as WorkItem);
		} catch (e) {
			items = before;
			offList = beforeOffList;
			toast.error(errorText(e, m.wi_error_save()));
		}
	}
	async function createLabel(name: string): Promise<string | undefined> {
		try {
			const l = await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/labels', { params: { path: { ws: slug, ref } }, body: { name, color: '#64748b' } }));
			projectLabels = [...projectLabels, l];
			return l.id;
		} catch (e) {
			toast.error(errorText(e, m.wi_error_save()));
		}
	}
	const cardLabels = (item: WorkItem) => projectLabels.filter((l) => item.label_ids?.includes(l.id));
	// The card's due date opens a date picker; only one card's picker is open at a time.
	let duePicking = $state<string | null>(null);
	const stateOf = (id: string) => states.find((s) => s.id === id);
	const names = (ids: string[]) => ids.map((id) => personName(id) || '?');
	async function copy(text: string) {
		try {
			await navigator.clipboard.writeText(text);
			toast.success(m.wi_copied());
		} catch {
			toast.error(text);
		}
	}
	const linkTo = (item: WorkItem) => `${location.origin}/workspaces/${slug}/projects/${ref}/work-items?peek=${item.sequence}`;

	// Escape closes an item that floats or fills the page (a side panel stays, as it always has). Heard in the capture
	// phase, so a menu or field that handles the key itself cannot hide it from here.
	$effect(() => {
		if (!peeked || peekMode === 'side') return;
		const onKey = (e: KeyboardEvent) => {
			if (e.key === 'Escape' && !document.querySelector('[role="menu"][data-state="open"]')) closePeek(true);
		};
		document.addEventListener('keydown', onKey, true);
		return () => document.removeEventListener('keydown', onKey, true);
	});

	// Archiving and deleting take an item out of the lists at once; the toast offers to undo it.
	async function archiveItem(item: WorkItem) {
		try {
			await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/archive', { params: { path: { ws: slug, ref, seq: item.sequence } } }));
			gone(item);
			toast.success(m.wi_archived({ identifier: item.identifier }), {
				action: {
					label: m.wi_undo(),
					onClick: async () => {
						await client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/archive', { params: { path: { ws: slug, ref, seq: item.sequence } } });
						refresh();
					}
				}
			});
		} catch (e) {
			toast.error(errorText(e, m.wi_error_archive()));
		}
	}
	async function deleteItem(item: WorkItem) {
		if (!(await confirmDialog({ title: m.wi_confirm_delete({ identifier: item.identifier }), description: m.wi_confirm_delete_hint(), action: m.confirm_delete() }))) return;
		try {
			await ok(client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}', { params: { path: { ws: slug, ref, seq: item.sequence } } }));
			gone(item);
			toast.success(m.wi_deleted({ identifier: item.identifier }), {
				action: {
					label: m.wi_undo(),
					onClick: async () => {
						await client.POST('/api/v2/workspaces/{ws}/projects/{ref}/trash/work-items/{id}/restore', { params: { path: { ws: slug, ref, id: item.id } } });
						refresh();
					}
				}
			});
		} catch (e) {
			toast.error(errorText(e, m.wi_error_delete()));
		}
	}
	function gone(item: WorkItem) {
		items = items.filter((i) => i.id !== item.id);
		if (offList?.id === item.id) offList = null;
		if (peekSeq === item.sequence) closePeek();
	}

	function setLayout(l: string) {
		const q = new URLSearchParams(page.url.search);
		if (l === defaultLayout) q.delete('layout');
		else q.set('layout', l);
		goto(`?${q}`);
	}
	function drop(stateId: string) {
		const item = items.find((i) => i.id === dragging);
		dragging = dragOver = null;
		if (item && item.state_id !== stateId) update(item, { state_id: stateId }, { completed: states.find((s) => s.id === stateId)?.state_group === 'completed' });
	}

	const workspaceRole = $derived(session.workspaces.find((w) => w.slug === slug)?.role);
	const canReorderStates = $derived(
		(stateOrderAccess?.route === base && stateOrderAccess.projectAdmin) || workspaceRole === 'owner' || workspaceRole === 'admin'
	);
	let draggedState = $state<string | null>(null);
	let savingState = $state(false);

	async function changeStateColor(state: State, color: string) {
		if (!canReorderStates || savingState || state.color === color) return;
		const route = base;
		savingState = true;
		stateVersion++;
		inflight++;
		states = states.map((s) => s.id === state.id ? { ...s, color } : s);
		try {
			await ok(client.PATCH('/api/v2/workspaces/{ws}/projects/{ref}/states/{id}', {
				params: { path: { ws: slug, ref, id: state.id } }, body: { color }
			}));
		} catch (e) {
			if (base === route) {
				states = states.map((s) => s.id === state.id ? { ...s, color: state.color } : s);
				toast.error(errorText(e, m.ps_error_state()));
				stale = true;
			}
		} finally {
			savingState = false;
			inflight--;
			if (inflight === 0 && stale) {
				stale = false;
				refresh();
			}
		}
	}

	async function moveState(id: string, to: number) {
		const from = states.findIndex((s) => s.id === id);
		if (!canReorderStates || savingState || from < 0 || to < 0 || to >= states.length || from === to) return;
		const before = states;
		const next = [...before];
		next.splice(to, 0, next.splice(from, 1)[0]);
		const route = base;
		savingState = true;
		stateVersion++;
		inflight++;
		states = next;
		try {
			const saved = await ok(client.PUT('/api/v2/workspaces/{ws}/projects/{ref}/states/order', {
				params: { path: { ws: slug, ref } }, body: { ids: next.map((s) => s.id) }
			}));
			if (base === route) states = saved.items;
		} catch (e) {
			if (base === route) {
				states = before;
				toast.error(errorText(e, m.wi_state_order_error()));
				stale = true;
			}
		} finally {
			savingState = false;
			inflight--;
			if (inflight === 0 && stale) {
				stale = false;
				refresh();
			}
		}
	}

	function dropState(e: DragEvent, target: string) {
		e.preventDefault();
		const id = draggedState;
		draggedState = dragOver = null;
		if (!id) {
			drop(target);
			return;
		}
		if (id === target) return;
		const from = states.findIndex((s) => s.id === id);
		const to = states.findIndex((s) => s.id === target);
		const rect = (e.currentTarget as HTMLElement).getBoundingClientRect();
		const after = e.clientX > rect.left + rect.width / 2;
		moveState(id, to + Number(after) - Number(from < to));
	}

	async function setCycle(item: WorkItem, cycleId: string) {
		try {
			await ok(client.PUT('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/cycle', { params: { path: { ws: slug, ref, seq: item.sequence } }, body: { cycle_id: cycleId || null } }));
			patchItem(item, { ...item, cycle_id: cycleId || null } as WorkItem);
		} catch (e) {
			toast.error(errorText(e, m.wi_error_cycle()));
		}
	}

	// Empty chips would repeat on every row; they show when the row is hovered or has focus.
	const quiet = 'opacity-0 group-hover:opacity-100 group-focus-within:opacity-100';

	// The control that opened the peek, so an explicit close can put focus back on it. Only open()
	// records one; only an explicit close spends it (Close button, backdrop, permitted Escape).
	// Back/Forward, in-peek navigation and programmatic closes never move focus.
	let peekOpener: { seq: number; el: HTMLElement } | null = null;
	function open(item: WorkItem) {
		const el = document.activeElement;
		peekOpener =
			el instanceof HTMLElement && el !== document.body && !el.closest('[data-testid="peek"]') ? { seq: item.sequence, el } : null;
		const q = new URLSearchParams(page.url.search);
		q.set('peek', String(item.sequence));
		goto(`?${q}`);
	}
	async function closePeek(restoreFocus = false) {
		const seq = peekSeq;
		const opener = restoreFocus && peekOpener?.seq === seq ? peekOpener.el : null;
		peekOpener = null;
		const q = new URLSearchParams(page.url.search);
		q.delete('peek');
		await goto(q.size ? `?${q}` : page.url.pathname);
		await tick();
		if (!restoreFocus) return;
		requestAnimationFrame(() => {
			if (page.url.searchParams.get('peek')) return; // reopened at once: leave focus where the person put it
			const target =
				(document.querySelector('[data-peek-opener="' + seq + '"]') as HTMLElement | null) ??
				(opener?.isConnected ? opener : null) ??
				(document.querySelector('[data-testid="view-filters"]') as HTMLElement | null);
			target?.focus({ preventScroll: true });
		});
	}

	async function quickAdd(state: State) {
		const title = draft.trim();
		if (!title) {
			adding = null;
			return;
		}
		try {
			const item = await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/work-items', { params: { path: { ws: slug, ref } }, body: { title, state_id: state.id } }));
			items = [item, ...items];
			draft = '';
		} catch (e) {
			toast.error(errorText(e, m.wi_error_create()));
		}
	}

	// Rows picked with the checkbox or with x; a bar above the list changes them together.
	let picked = $state<string[]>([]);
	const togglePick = (id: string) => (picked = picked.includes(id) ? picked.filter((x) => x !== id) : [...picked, id]);
	// Archive or delete every picked row at once; one toast offers to undo all of them.
	async function pickedRemove(kind: 'archive' | 'delete') {
		const rows = items.filter((i) => picked.includes(i.id));
		if (kind === 'delete' && !(await confirmDialog({ title: m.wi_confirm_delete_many({ count: rows.length }), description: m.wi_confirm_delete_hint(), action: m.confirm_delete() }))) return;
		const done: WorkItem[] = [];
		for (const item of rows) {
			try {
				if (kind === 'archive') await ok(client.POST('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/archive', { params: { path: { ws: slug, ref, seq: item.sequence } } }));
				else await ok(client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}', { params: { path: { ws: slug, ref, seq: item.sequence } } }));
				done.push(item);
				gone(item);
			} catch (e) {
				toast.error(errorText(e, kind === 'archive' ? m.wi_error_archive() : m.wi_error_delete()));
			}
		}
		picked = [];
		if (!done.length) return;
		toast.success(kind === 'archive' ? m.wi_bulk_archived({ count: done.length }) : m.wi_bulk_deleted({ count: done.length }), {
			action: {
				label: m.wi_undo(),
				onClick: async () => {
					for (const item of done) {
						if (kind === 'archive') await client.DELETE('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}/archive', { params: { path: { ws: slug, ref, seq: item.sequence } } });
						else await client.POST('/api/v2/workspaces/{ws}/projects/{ref}/trash/work-items/{id}/restore', { params: { path: { ws: slug, ref, id: item.id } } });
					}
					refresh();
				}
			}
		});
	}
	async function pickedUpdate(changes: WorkItemUpdate, local: Record<string, unknown> = {}) {
		const rows = items.filter((i) => picked.includes(i.id));
		await Promise.all(rows.map((i) => update(i, changes, local)));
		picked = [];
	}

	// `changes` is what the API receives; `local` only adjusts the optimistic copy until the server answers.
	async function update(item: WorkItem, changes: WorkItemUpdate, local: Record<string, unknown> = {}) {
		inflight++;
		try {
			await save(item, changes, local);
		} finally {
			inflight--;
			if (inflight === 0 && stale) {
				stale = false;
				refresh();
			}
		}
	}
	async function save(item: WorkItem, changes: WorkItemUpdate, local: { [key: string]: unknown }) {
		const before = items;
		const beforeOffList = offList;
		patchItem(item, { ...item, ...changes, ...local } as WorkItem);
		try {
			const saved = await ok(client.PATCH('/api/v2/workspaces/{ws}/projects/{ref}/work-items/{seq}', { params: { path: { ws: slug, ref, seq: item.sequence } }, body: changes }));
			patchItem(item, saved);
		} catch (e) {
			items = before;
			offList = beforeOffList;
			toast.error(errorText(e, m.wi_error_save()));
		}
	}
</script>

{#snippet boardColorPicker(state: State)}
	<StateColorPicker compact value={state.color} label={m.wi_state_color_of({ name: state.name })} disabled={savingState} onchange={(color) => changeStateColor(state, color)} />
{/snippet}


<div class="relative flex h-full min-w-0">
	<div class="flex min-w-0 flex-1 flex-col">
		<header class="flex h-12 shrink-0 items-center gap-2 border-b px-4 text-sm">
			<span class="whitespace-nowrap font-medium">{m.nav_work_items()}</span>
			<span class="rounded bg-muted px-1.5 text-xs text-muted-foreground" data-testid="count">{shown.length === items.length ? items.length : `${shown.length} of ${items.length}`}</span>
			<div class="ml-auto flex rounded-lg border bg-card p-0.5" role="group" aria-label={m.wi_layout()}>
				{#each [{ id: 'list', label: m.wi_layout_list(), icon: ListIcon }, { id: 'board', label: m.wi_layout_board(), icon: KanbanIcon }, { id: 'table', label: m.wi_layout_table(), icon: TableIcon }, { id: 'calendar', label: m.wi_layout_calendar(), icon: CalendarDaysIcon }, { id: 'timeline', label: m.wi_layout_timeline(), icon: GanttIcon }] as l (l.id)}
					<button class="rounded p-1.5 {layout === l.id ? 'bg-accent' : 'text-muted-foreground hover:bg-accent/60'}" aria-label={l.label} title={l.label} aria-pressed={layout === l.id} onclick={() => setLayout(l.id)}>
						<l.icon class="size-4" />
					</button>
				{/each}
			</div>
			<button data-testid="view-filters" class="grid size-8 place-items-center rounded-md border hover:bg-accent {filtersOpen ? 'bg-accent' : ''}" aria-label={m.hd_filters()} title={m.hd_filters()} aria-pressed={filtersOpen} onclick={() => (filtersOpen = !filtersOpen)}><FunnelIcon class="size-4" /></button>
			<DropdownMenu.Root>
				<DropdownMenu.Trigger class="flex h-8 items-center gap-1.5 rounded-md border px-2.5 text-xs hover:bg-accent" data-testid="display-menu"><SlidersIcon class="size-3.5" /> {m.disp_title()}</DropdownMenu.Trigger>
				<DropdownMenu.Content align="end" class="w-56">
					<DropdownMenu.Label>{m.disp_group_by()}</DropdownMenu.Label>
					<DropdownMenu.RadioGroup value={grouping.by} onValueChange={(v) => setGrouping({ by: v as Grouping['by'] })}>
						<DropdownMenu.RadioItem value="state">{m.disp_state()}</DropdownMenu.RadioItem>
						<DropdownMenu.RadioItem value="priority">{m.disp_priority()}</DropdownMenu.RadioItem>
						<DropdownMenu.RadioItem value="none">{m.disp_group_none()}</DropdownMenu.RadioItem>
					</DropdownMenu.RadioGroup>
					<DropdownMenu.Separator />
					<DropdownMenu.Label>{m.disp_order_by()}</DropdownMenu.Label>
					<DropdownMenu.RadioGroup value={grouping.order} onValueChange={(v) => setGrouping({ order: v as Grouping['order'] })}>
						<DropdownMenu.RadioItem value="default">{m.disp_order_default()}</DropdownMenu.RadioItem>
						<DropdownMenu.RadioItem value="priority">{m.disp_priority()}</DropdownMenu.RadioItem>
						<DropdownMenu.RadioItem value="due">{m.disp_due()}</DropdownMenu.RadioItem>
						<DropdownMenu.RadioItem value="title">{m.wi_col_title()}</DropdownMenu.RadioItem>
					</DropdownMenu.RadioGroup>
					<DropdownMenu.Separator />
					<DropdownMenu.Label>{m.disp_properties()}</DropdownMenu.Label>
					{#each [{ k: 'state', label: m.disp_state() }, { k: 'priority', label: m.disp_priority() }, { k: 'due', label: m.disp_due() }, { k: 'assignees', label: m.disp_assignees() }, { k: 'estimate', label: m.disp_estimate() }] as o (o.k)}
						<DropdownMenu.CheckboxItem checked={display[o.k as keyof Shown]} onCheckedChange={() => setDisplay(o.k as keyof Shown)} closeOnSelect={false}>{o.label}</DropdownMenu.CheckboxItem>
					{/each}
				</DropdownMenu.Content>
			</DropdownMenu.Root>
			<a class="flex h-8 items-center rounded-md border px-2.5 text-xs hover:bg-accent" href="/app/{slug}/analytics?projects={ref}">{m.nav_analytics()}</a>
			{#if canEdit}<button class="flex h-8 items-center rounded-md bg-primary px-3 text-xs font-medium text-primary-foreground hover:bg-primary/90" onclick={() => openNewItem(ref)}>{m.hd_add()}</button>{/if}
			<DropdownMenu.Root>
				<DropdownMenu.Trigger class="grid size-8 place-items-center rounded-md hover:bg-accent" aria-label={m.hd_more()} data-testid="header-more"><MoreIcon class="size-4" /></DropdownMenu.Trigger>
				<DropdownMenu.Content align="end" class="w-48">
					<DropdownMenu.Item onSelect={() => window.open(href, '_blank', 'noopener')}><ExternalLinkIcon class="size-4" />{m.hd_open_tab()}</DropdownMenu.Item>
					<DropdownMenu.Item onSelect={copyLink}><LinkIcon class="size-4" />{m.hd_copy_link()}</DropdownMenu.Item>
					<DropdownMenu.Item onSelect={() => (window.location.href = `/api/v2/workspaces/${slug}/work-items/export.csv?projects=${encodeURIComponent(ref)}`)}><DownloadIcon class="size-4" />{m.hd_export()}</DropdownMenu.Item>
				</DropdownMenu.Content>
			</DropdownMenu.Root>
		</header>

		{#if filtersOpen}<ViewsBar {slug} {ref} {states} {cycles} {layout} {filters} canShare={canEdit} saved={project?.features?.views !== false} />{/if}
		{#if capped}
			<p class="border-b bg-muted/40 px-4 py-2 text-xs text-muted-foreground" role="status" data-testid="capped">Showing the newest {items.length} work items. Older ones are not loaded in this view.</p>
		{/if}
		{#if peekSeq && !peeked && peekLoading}
			<p class="border-b bg-muted/40 px-4 py-2 text-xs text-muted-foreground" role="status" data-testid="peek-loading">{m.common_loading()}</p>
		{:else if peekSeq && !peeked && peekUnavailable}
			<p class="border-b bg-muted/40 px-4 py-2 text-xs text-muted-foreground" role="status" data-testid="peek-unavailable">{m.wi_peek_unavailable()}</p>
		{/if}
		{#if loading}
			<!-- Rows that stand where the items will be, so the page does not jump when they arrive. -->
			<div class="divide-y" role="status" aria-label={m.common_loading()} data-testid="list-loading">
				{#each [0, 1, 2, 3, 4, 5] as n (n)}
					<div class="flex h-12 items-center gap-3 px-4"><Skeleton class="size-4" /><Skeleton class="h-3 w-14" /><Skeleton class="h-3 flex-1 max-w-72" /><Skeleton class="ml-auto h-6 w-20" /></div>
				{/each}
			</div>
		{:else if failed}
			<p class="p-6 text-sm" role="alert">{failed}</p>
		{:else if layout === 'board'}
			<div class="flex flex-1 gap-3 overflow-x-auto p-3" data-testid="board">
				{#each boardGroups as g, column (g.state.id)}
					{@const collapsed = collapsedIds.includes(g.state.id)}
					{@const toggleLabel = collapsed ? m.wi_expand_column() : m.wi_collapse_column()}
					<section
						aria-label={g.state.name}
						class="relative flex {collapsed ? 'w-10' : 'w-72'} shrink-0 flex-col rounded-lg bg-muted/50 {dragOver === g.state.id ? 'ring-2 ring-primary/50' : ''}"
						ondragover={(e) => (e.preventDefault(), (dragOver = g.state.id))}
						ondragleave={() => (dragOver = dragOver === g.state.id ? null : dragOver)}
						ondrop={(e) => dropState(e, g.state.id)}
					>
						<button
							type="button"
							class="absolute right-2 top-1.5 z-10 grid size-6 place-items-center rounded text-muted-foreground hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring"
							title={toggleLabel}
							aria-label={toggleLabel}
							aria-expanded={!collapsed}
							onclick={() => toggleColumn(g.state.id)}
						>
							{#if collapsed}<MaximizeIcon class="size-4" aria-hidden="true" />
							{:else}<MinimizeIcon class="size-4" aria-hidden="true" />{/if}
						</button>
						{#if collapsed}
							<div class="flex min-h-0 flex-col items-center gap-2 pb-3 pt-10 text-sm">
								{#if canReorderStates}
									{@render boardColorPicker(g.state)}
								{:else}
									<span class="size-2.5 shrink-0 rounded-full" style:background-color={g.state.color || defaultStateColor}></span>
								{/if}
								<span class="min-h-0 truncate font-medium [writing-mode:vertical-rl]">{g.state.name}</span>
								<span class="text-muted-foreground">{g.items.length}</span>
							</div>
						{:else}
							<div class="relative flex h-9 shrink-0 items-center gap-2 pl-3 pr-9 text-sm">
								<div
									class="flex h-full min-w-0 flex-1 items-center gap-2 {canReorderStates && !savingState ? 'cursor-grab' : ''}"
									role="group"
									data-state-header
									draggable={canReorderStates && !savingState}
									ondragstart={(e) => {
										if (!canReorderStates || savingState || !e.dataTransfer) return;
										draggedState = g.state.id;
										e.dataTransfer.effectAllowed = 'move';
										e.dataTransfer.setData('application/x-alur-state', g.state.id);
									}}
									ondragend={() => (draggedState = dragOver = null)}
								>
									{#if canReorderStates}<GripIcon class="size-4 shrink-0 text-muted-foreground" />{/if}
									{#if canReorderStates}
										<span class="size-2.5 shrink-0" aria-hidden="true"></span>
									{:else}
										<span class="size-2.5 shrink-0 rounded-full" style:background-color={g.state.color || defaultStateColor}></span>
									{/if}
									<span class="truncate font-medium">{g.state.name}</span>
									<span class="text-muted-foreground">{g.items.length}</span>
								</div>
								{#if canReorderStates}
									<!-- The picker sits outside the draggable header. -->
									<div class="absolute left-9 grid place-items-center">
										{@render boardColorPicker(g.state)}
									</div>
									<DropdownMenu.Root>
										<DropdownMenu.Trigger class="grid size-6 shrink-0 place-items-center rounded hover:bg-accent" aria-label={m.wi_state_order_menu({ name: g.state.name })}><MoreIcon class="size-4" /></DropdownMenu.Trigger>
										<DropdownMenu.Content align="end">
											<DropdownMenu.Item disabled={savingState || column === 0} onSelect={() => moveState(g.state.id, column - 1)}>{m.wi_state_order_left()}</DropdownMenu.Item>
											<DropdownMenu.Item disabled={savingState || column === states.length - 1} onSelect={() => moveState(g.state.id, column + 1)}>{m.wi_state_order_right()}</DropdownMenu.Item>
										</DropdownMenu.Content>
									</DropdownMenu.Root>
								{/if}
							</div>
							<div class="flex min-h-16 flex-1 flex-col gap-2 overflow-y-auto px-2 pb-2">
								{#each g.items as item (item.id)}
									<div
										role="group"
										aria-label={item.identifier}
										draggable={canEdit}
										class="group rounded-md border bg-card p-3 text-sm shadow-xs hover:border-primary/40 {dragging === item.id ? 'opacity-40' : ''} {peekSeq === item.sequence ? 'ring-1 ring-primary/40' : ''}"
										ondragstart={() => (dragging = item.id)}
										ondragend={() => (dragging = dragOver = null)}
									>
										<div role="button" tabindex="0" data-peek-opener={item.sequence} class="cursor-pointer" onclick={() => open(item)} onkeydown={(e) => e.key === 'Enter' && open(item)}>
											<div class="text-xs text-muted-foreground">{item.identifier}</div>
											<div class="mt-1 font-medium">{item.title}</div>
										</div>
										{#if item.sub_items_total || item.criteria_total || item.blocked}<div class="mt-2 flex flex-wrap items-center gap-1.5"><BlockedFlag {item} /><SubProgress {item} /><CriteriaProgress {item} /></div>{/if}
										<!-- As in Plane: the state, priority and assignees are pickers on the card itself. -->
										<div class="mt-2 flex flex-wrap items-center gap-1.5">
											{#if canEdit}
												<PillPicker label={m.wi_col_state()} searchable searchLabel={m.wi_search_states()} value={item.state_id} options={states.map((state) => ({ value: state.id, label: state.name, color: state.color || '#a1a1aa' }))} onchange={(state_id) => update(item, { state_id }, { completed: stateOf(state_id)?.state_group === 'completed' })} class="h-6! w-auto! max-w-40 shrink-0 border-border! px-1.5! text-xs!" />
												<PillPicker label={m.wi_col_priority()} value={item.priority} options={priorityOptions} onchange={(priority) => update(item, { priority: priority as WorkItem['priority'] }, { priority: priority as WorkItem['priority'] })} class="h-6! w-auto! shrink-0 border-border! px-1.5! text-xs!" />
												{:else}
												<span class="flex h-6 items-center gap-1.5 rounded-md border px-1.5 text-xs"><span class="size-2.5 rounded-full" style="background:{stateOf(item.state_id)?.color || '#a1a1aa'}" aria-hidden="true"></span>{stateOf(item.state_id)?.name ?? ''}</span>
												<span class="flex h-6 items-center gap-1 rounded-md border px-1.5 text-xs {priorityClass[item.priority]}"><PriorityIcon priority={item.priority} class="size-3.5" />{priorityLabel[item.priority]}</span>
											{/if}
											{#if canEdit}
												<Popover.Root open={duePicking === item.id} onOpenChange={(open) => (duePicking = open ? item.id : null)}>
													<Popover.Trigger aria-label={m.wi_due_of({ identifier: item.identifier }) + (item.due_date ? ': ' + formatDate(item.due_date) : '')} class="flex h-6 items-center gap-1 rounded-md border px-1.5 text-xs hover:bg-accent {isOverdue(item) ? 'border-red-300 text-red-700 dark:text-red-400' : item.due_date ? 'text-foreground' : 'text-muted-foreground'}">
														<CalendarIcon class="size-3.5" aria-hidden="true" />{item.due_date ? formatDate(item.due_date) : m.wi_col_due()}
													</Popover.Trigger>
													<Popover.Content align="start" class="w-auto p-2">
														<DatePicker id={`due-${item.id}`} class="h-8 rounded-md border bg-background px-2 text-sm" value={item.due_date ?? ''} onpick={(value) => { duePicking = null; update(item, { due_date: value || null }, { due_date: value || null }); }} />
													</Popover.Content>
												</Popover.Root>
												<MemberPick label={m.people_title()} placeholder={m.cw_assign()} searchLabel={m.wi_search_members()} options={memberOptions} selected={item.assignee_ids} onchange={(ids) => update(item, { assignees: ids }, { assignee_ids: ids })} class="h-6!" />
												<LabelPick label={m.wi_labels_of()} searchLabel={m.wi_search_labels()} options={labelOptions} selected={item.label_ids ?? []} onchange={(ids) => setLabels(item, ids)} oncreate={createLabel} />
											{:else}
												<span class="flex h-6 items-center gap-1 rounded-md border px-1.5 text-xs {isOverdue(item) ? 'border-red-300 text-red-700 dark:text-red-400' : item.due_date ? 'text-foreground' : 'text-muted-foreground'}">
													<CalendarIcon class="size-3.5" aria-hidden="true" />{item.due_date ? formatDate(item.due_date) : m.wi_col_due()}
												</span>
											{/if}
											{#if project?.features?.pages !== false}<PagesMenu slug={slug} project={ref} {item} {canEdit} />{/if}
										</div>
										{#if cardLabels(item).length}
											<div class="mt-2 flex flex-wrap items-center gap-1.5">
												{#each cardLabels(item) as label (label.id)}
													<span class="inline-flex h-5 items-center gap-1.5 rounded-full border px-2 text-[11px]"><span class="size-2 rounded-full" style="background:{label.color}" aria-hidden="true"></span>{label.name}</span>
												{/each}
											</div>
										{/if}
									</div>
								{/each}
								{#if canEdit}
									{#if adding === g.state.id}
										<form class="rounded-md border bg-card p-2" onsubmit={(e) => (e.preventDefault(), quickAdd(g.state))}>
											<!-- svelte-ignore a11y_autofocus -->
											<input autofocus class="w-full bg-transparent text-sm outline-none" placeholder={m.wi_new_title_placeholder()} aria-label={m.wi_new_title_label()} bind:value={draft} onblur={() => !draft && (adding = null)} onkeydown={(e) => e.key === 'Escape' && (adding = null)} />
										</form>
									{:else}
										<button class="flex items-center gap-2 rounded-md px-2 py-1.5 text-left text-sm text-muted-foreground hover:bg-accent/60" onclick={() => ((adding = g.state.id), (draft = ''))}>
											<PlusIcon class="size-4" /> {m.wi_new_item()}
										</button>
									{/if}
								{/if}
							</div>
						{/if}
					</section>
				{/each}
				<div class="w-1 shrink-0" aria-hidden="true"></div>
			</div>
		{:else if layout === 'calendar'}
			<CalendarView items={shown} {open} {peekSeq} />
		{:else if layout === 'timeline'}
			<TimelineView items={shown} {states} {open} {peekSeq} />
		{:else if layout === 'table'}
			<div class="flex-1 overflow-auto" onscroll={(e) => (scrollTop = e.currentTarget.scrollTop)} bind:clientHeight={viewport}>
				<table class="w-full min-w-[56rem] text-sm" data-testid="table" aria-rowcount={shown.length + 1} data-rows-drawn={rows.length}>
					<thead class="sticky top-0 bg-muted/60 text-left text-xs text-muted-foreground backdrop-blur">
						<tr>
							<th class="w-28 px-4 py-2 font-medium">{m.wi_col_id()}</th>
							<th class="px-2 py-2 font-medium">{m.wi_col_title()}</th>
							<th class="w-40 px-2 py-2 font-medium">{m.wi_col_state()}</th>
							<th class="w-36 px-2 py-2 font-medium">{m.wi_col_priority()}</th>
							<th class="w-40 px-2 py-2 font-medium">{m.wi_col_start()}</th>
							<th class="w-40 px-2 py-2 font-medium">{m.wi_col_due()}</th>
						</tr>
					</thead>
					<tbody>
						{#if first > 0}<tr aria-hidden="true" style="height:{first * ROW}px"><td colspan="6"></td></tr>{/if}
						{#each rows as item, n (item.id)}
							<tr class="h-10 border-b hover:bg-accent/40 {peekSeq === item.sequence ? 'bg-accent/60' : ''}" aria-rowindex={first + n + 2}>
								<td class="px-4 py-1.5 text-xs text-muted-foreground">{item.identifier}</td>
								<td class="px-2 py-1.5"><button data-peek-opener={item.sequence} class="text-left font-medium hover:underline" onclick={() => open(item)}>{item.title}</button></td>
								<td class="px-2 py-1.5">
									<select class="h-7 w-full rounded border bg-transparent px-1 text-xs" aria-label={m.wi_state_of({ identifier: item.identifier })} disabled={!canEdit} value={item.state_id} onchange={(e) => update(item, { state_id: e.currentTarget.value })}>
										{#each states as s (s.id)}<option value={s.id}>{s.name}</option>{/each}
									</select>
								</td>
								<td class="px-2 py-1.5">
									<select class="h-7 w-full rounded border bg-transparent px-1 text-xs {priorityClass[item.priority]}" aria-label={m.wi_priority_of({ identifier: item.identifier })} disabled={!canEdit} value={item.priority} onchange={(e) => update(item, { priority: e.currentTarget.value as WorkItem['priority'] })}>
										{#each priorities as p (p)}<option value={p}>{priorityLabel[p]}</option>{/each}
									</select>
								</td>
								<td class="px-2 py-1.5"><input type="date" class="h-7 rounded border bg-transparent px-1 text-xs {item.start_date ? '' : 'text-muted-foreground/60'}" aria-label={m.wi_start_of({ identifier: item.identifier })} disabled={!canEdit} value={item.start_date ?? ''} onchange={(e) => update(item, { start_date: e.currentTarget.value || null })} /></td>
								<td class="px-2 py-1.5"><input type="date" class="h-7 rounded border bg-transparent px-1 text-xs {isOverdue(item) ? 'text-red-700 dark:text-red-400' : item.due_date ? '' : 'text-muted-foreground/60'}" aria-label={m.wi_due_of({ identifier: item.identifier })} disabled={!canEdit} value={item.due_date ?? ''} onchange={(e) => update(item, { due_date: e.currentTarget.value || null })} /></td>
							</tr>
						{:else}
							<tr><td colspan="6" class="px-4 py-10 text-center text-muted-foreground">{m.wi_none()}</td></tr>
						{/each}
						{#if last < shown.length}<tr aria-hidden="true" style="height:{(shown.length - last) * ROW}px"><td colspan="6"></td></tr>{/if}
					</tbody>
				</table>
			</div>
		{:else}
			{#if picked.length > 0}
				<div class="flex h-11 shrink-0 items-center gap-2 border-b bg-accent/40 px-4 text-sm" role="toolbar" aria-label={m.wi_picked({ count: picked.length })} data-testid="pick-bar">
					<span class="font-medium">{m.wi_picked({ count: picked.length })}</span>
					<DropdownMenu.Root>
						<DropdownMenu.Trigger class="h-7 rounded-md border bg-background px-2 text-xs">{m.wi_pick_state()}</DropdownMenu.Trigger>
						<DropdownMenu.Content align="start">
							{#each states as s (s.id)}
								<DropdownMenu.Item onclick={() => pickedUpdate({ state_id: s.id }, { completed: s.state_group === 'completed' })}>{s.name}</DropdownMenu.Item>
							{/each}
						</DropdownMenu.Content>
					</DropdownMenu.Root>
					<DropdownMenu.Root>
						<DropdownMenu.Trigger class="h-7 rounded-md border bg-background px-2 text-xs">{m.wi_pick_priority()}</DropdownMenu.Trigger>
						<DropdownMenu.Content align="start">
							{#each priorities as p (p)}
								<DropdownMenu.Item onclick={() => pickedUpdate({ priority: p })}>{priorityLabel[p]}</DropdownMenu.Item>
							{/each}
						</DropdownMenu.Content>
					</DropdownMenu.Root>
					<button class="h-7 rounded-md border bg-background px-2 text-xs" onclick={() => pickedRemove('archive')}>{m.wi_menu_archive()}</button>
					<button class="h-7 rounded-md border bg-background px-2 text-xs text-red-700 dark:text-red-400" onclick={() => pickedRemove('delete')}>{m.wi_menu_delete()}</button>
					<button class="ml-auto text-xs text-muted-foreground hover:text-foreground" onclick={() => (picked = [])}>{m.wi_pick_clear()}</button>
				</div>
			{/if}
			<div class="flex-1 overflow-y-auto" data-testid="list" data-rows-drawn={[...listWindow.values()].reduce((n, w) => n + w.to - w.from, 0)} onscroll={(e) => (listScroll = e.currentTarget.scrollTop)} bind:clientHeight={listView}>
				{#each groups as g (g.id)}
					{@const w = listWindow.get(g.id) ?? { from: 0, to: g.items.length }}
					<section
						aria-label={g.name}
						class={dragOver === g.id ? 'ring-2 ring-inset ring-primary/50' : ''}
						ondragover={(e) => dragging && (e.preventDefault(), (dragOver = g.id))}
						ondragleave={() => (dragOver = dragOver === g.id ? null : dragOver)}
						ondrop={(e) => (e.preventDefault(), dropOn(g))}
					>
						<div class="sticky top-0 z-10 flex h-9 items-center gap-2 border-b bg-muted/60 px-4 text-sm backdrop-blur">
							{#if g.state}<span class="size-2.5 rounded-full" style="background:{g.color || '#a1a1aa'}"></span>{/if}
							<span class="font-medium">{g.name}</span>
							<span class="text-muted-foreground">{g.items.length}</span>
							<!-- An empty group is one thin line, and its way to add is on that line; a group with items has it below them. -->
							{#if canEdit && g.state && g.items.length === 0 && adding !== g.id}
								<button class="ml-auto flex items-center gap-1 rounded px-1.5 py-0.5 text-xs text-muted-foreground hover:bg-accent" onclick={() => ((adding = g.id), (draft = ''))}>
									<PlusIcon class="size-3.5" /> {m.wi_new_item()}
								</button>
							{/if}
						</div>

						{#if w.from > 0}<div aria-hidden="true" style="height:{w.from * LIST_ROW}px"></div>{/if}
						{#each g.items.slice(w.from, w.to) as item (item.id)}
							<div role="group" data-row aria-label={item.identifier} draggable={canEdit} ondragstart={() => (dragging = item.id)} ondragend={() => (dragging = dragOver = null)} class="group flex h-12 items-center gap-3 border-b px-4 text-sm hover:bg-accent/50 {dragging === item.id ? 'opacity-40' : ''} {peekSeq === item.sequence ? 'bg-accent/60 ring-1 ring-inset ring-primary/40' : ''}">
								<input type="checkbox" data-pick class="size-4 shrink-0 accent-primary" checked={picked.includes(item.id)} onchange={() => togglePick(item.id)} aria-label={m.wi_pick({ id: item.identifier })} disabled={!canEdit} />
								<span class="w-24 shrink-0 text-xs text-muted-foreground max-md:w-16">{item.identifier}</span>
								<button data-peek-opener={item.sequence} class="min-w-0 flex-1 truncate text-left font-medium" onclick={() => open(item)}>{#if typeOf(item.type_id)?.icon}<span class="mr-1.5" aria-hidden="true" title={typeOf(item.type_id)?.name}>{typeOf(item.type_id)?.icon}</span>{/if}{item.title}</button>

								{#if display.state}
									<PillPicker label={m.wi_col_state()} disabled={!canEdit} value={item.state_id} options={states.map((state) => ({ value: state.id, label: state.name, color: state.color || '#a1a1aa' }))} onchange={(state_id) => update(item, { state_id }, { completed: stateOf(state_id)?.state_group === 'completed' })} class="h-7! w-auto! max-w-36 shrink-0 border-border! text-xs! max-md:hidden!" />
								{/if}
								{#if display.priority}
									<PillPicker label={m.wi_col_priority()} disabled={!canEdit} value={item.priority} options={priorityOptions} onchange={(priority) => update(item, { priority: priority as WorkItem['priority'] })} class="h-7! w-auto! shrink-0 border-border! text-xs! focus-visible:opacity-100 {priorityClass[item.priority]} {item.priority === 'none' ? quiet : ''}" />
								{/if}

								{#if display.estimate && item.estimate_point_id}
									<span class="flex h-7 items-center rounded-md border px-2 text-xs text-muted-foreground" title={m.est_label()}>{sizeLabel(item.estimate_point_id)}</span>
								{/if}

								<BlockedFlag {item} class="h-7!" />
								<SubProgress {item} class="h-7! {compact ? 'hidden' : ''} max-md:hidden" />
								<CriteriaProgress {item} class="h-7! {compact ? 'hidden' : ''} max-md:hidden" />

								{#if display.due}
									<span class="flex h-7 items-center gap-1.5 rounded-md border px-2 text-xs {compact ? 'hidden' : ''} {isOverdue(item) ? 'border-red-300 text-red-700 dark:text-red-400' : 'text-muted-foreground'} {item.due_date ? '' : quiet} max-md:hidden">
										<CalendarIcon class="size-3.5" /> {item.due_date ? formatDate(item.due_date) : m.wi_col_due()}
									</span>
								{/if}
								{#if display.assignees}
									<span class="flex h-7 min-w-9 items-center justify-center rounded-md border px-1.5 text-xs text-muted-foreground {compact ? 'hidden' : ''} {item.assignee_ids.length ? '' : quiet} max-md:hidden" role="img" aria-label={item.assignee_ids.length ? m.wi_assignee_names({ names: names(item.assignee_ids).join(', ') }) : m.wi_assignees({ count: 0 })}>
										{#if item.assignee_ids.length}
											<span class="flex -space-x-1.5">
												{#each item.assignee_ids.slice(0, 3) as id (id)}
													<span class="grid size-5 place-items-center rounded-full bg-muted text-[9px] font-medium text-foreground ring-2 ring-background" aria-hidden="true">{initials(personName(id) || '?')}</span>
												{/each}
											</span>
											{#if item.assignee_ids.length > 3}<span class="ml-1">+{item.assignee_ids.length - 3}</span>{/if}
										{:else}
											<UserIcon class="size-3.5" />
										{/if}
									</span>
								{/if}

								<DropdownMenu.Root>
									<DropdownMenu.Trigger class="rounded p-1 text-muted-foreground hover:bg-accent {quiet} focus-visible:opacity-100" aria-label={m.wi_row_menu({ identifier: item.identifier })}><MoreIcon class="size-4" /></DropdownMenu.Trigger>
									<DropdownMenu.Content align="end">
										<DropdownMenu.Item onclick={() => open(item)}>{m.wi_menu_open()}</DropdownMenu.Item>
										<DropdownMenu.Item onclick={() => copy(item.identifier)}>{m.wi_menu_copy_key()}</DropdownMenu.Item>
										<DropdownMenu.Item onclick={() => copy(linkTo(item))}>{m.wi_menu_copy_link()}</DropdownMenu.Item>
										{#if canEdit}
											<DropdownMenu.Separator />
											<DropdownMenu.Item onclick={() => archiveItem(item)}>{m.wi_menu_archive()}</DropdownMenu.Item>
											<DropdownMenu.Item onclick={() => deleteItem(item)} class="text-red-700 dark:text-red-400">{m.wi_menu_delete()}</DropdownMenu.Item>
										{/if}
									</DropdownMenu.Content>
								</DropdownMenu.Root>
							</div>
						{/each}
						{#if w.to < g.items.length}<div aria-hidden="true" style="height:{(g.items.length - w.to) * LIST_ROW}px"></div>{/if}

						{#if canEdit && g.state}
							{#if adding === g.id}
								<form class="flex h-11 items-center gap-2 border-b px-4" onsubmit={(e) => (e.preventDefault(), quickAdd(g.state!))}>
									<PlusIcon class="size-4 text-muted-foreground" />
									<!-- svelte-ignore a11y_autofocus -->
									<input autofocus class="flex-1 bg-transparent text-sm outline-none" placeholder={m.wi_new_title_placeholder_long()} aria-label={m.wi_new_title_label()} bind:value={draft} onblur={() => !draft && (adding = null)} onkeydown={(e) => e.key === 'Escape' && (adding = null)} />
								</form>
							{:else if g.items.length > 0}
								<button class="flex h-9 w-full items-center gap-2 border-b px-4 text-left text-sm text-muted-foreground hover:bg-accent/50" onclick={() => ((adding = g.id), (draft = ''))}>
									<PlusIcon class="size-4" /> {m.wi_new_item()}
								</button>
							{/if}
						{/if}
					</section>
				{/each}
			</div>
		{/if}
	</div>

	{#if peeked}
		{#if peekMode === 'center'}
			<button class="fixed inset-0 z-30 cursor-default bg-black/40 max-md:hidden" aria-label={m.common_close()} tabindex="-1" onclick={() => closePeek(true)}></button>
		{/if}
		<aside
			class="flex flex-col bg-card {peekMode === 'side'
				? 'shrink-0 border-l max-md:absolute max-md:inset-0 max-md:z-20 max-md:w-full md:w-[42%] md:min-w-[22rem] md:max-w-xl'
				: peekMode === 'center'
					? 'max-md:absolute max-md:inset-0 max-md:z-20 max-md:w-full md:fixed md:inset-0 md:z-40 md:m-auto md:h-[85vh] md:w-[min(56rem,92vw)] md:rounded-xl md:border md:shadow-2xl'
					: 'absolute inset-0 z-20 w-full'}"
			aria-label={m.wi_item_label({ identifier: peeked.identifier })}
			data-testid="peek"
			data-mode={peekMode}
		>
			<div class="flex h-12 shrink-0 items-center gap-2 border-b px-4">
				<span class="text-xs text-muted-foreground">{peeked.identifier}</span>
				<div class="ml-auto flex items-center gap-1.5">
					<ItemFollow {slug} {ref} seq={peeked.sequence} />
					<StarButton {slug} kind="work_item" id={peeked.id} />
					<button class="rounded p-1.5 hover:bg-accent" aria-label={m.peek_copy_link()} title={m.peek_copy_link()} onclick={() => copy(linkTo(peeked))}><LinkIcon class="size-4" /></button>
					{#if canEdit}
						<DropdownMenu.Root>
							<DropdownMenu.Trigger class="rounded p-1.5 hover:bg-accent" aria-label={m.wi_row_menu({ identifier: peeked.identifier })} data-testid="peek-menu"><MoreIcon class="size-4" /></DropdownMenu.Trigger>
							<DropdownMenu.Content align="end">
								<DropdownMenu.Item onclick={() => archiveItem(peeked)}>{m.wi_menu_archive()}</DropdownMenu.Item>
								<DropdownMenu.Item onclick={() => deleteItem(peeked)} class="text-red-700 dark:text-red-400">{m.wi_menu_delete()}</DropdownMenu.Item>
							</DropdownMenu.Content>
						</DropdownMenu.Root>
					{/if}
					<DropdownMenu.Root>
						<DropdownMenu.Trigger class="rounded p-1.5 hover:bg-accent max-md:hidden" aria-label={m.peek_mode()} title={m.peek_mode()}>
							{#if peekMode === 'side'}<PanelRightIcon class="size-4" />{:else if peekMode === 'center'}<SquareIcon class="size-4" />{:else}<MaximizeIcon class="size-4" />{/if}
						</DropdownMenu.Trigger>
						<DropdownMenu.Content align="end">
							<DropdownMenu.Label>{m.peek_mode()}</DropdownMenu.Label>
							<DropdownMenu.RadioGroup value={peekMode} onValueChange={(v) => setMode(v as 'side' | 'center' | 'full')}>
								<DropdownMenu.RadioItem value="side">{m.peek_mode_side()}</DropdownMenu.RadioItem>
								<DropdownMenu.RadioItem value="center">{m.peek_mode_center()}</DropdownMenu.RadioItem>
								<DropdownMenu.RadioItem value="full">{m.peek_mode_full()}</DropdownMenu.RadioItem>
							</DropdownMenu.RadioGroup>
						</DropdownMenu.Content>
					</DropdownMenu.Root>
					<button class="rounded p-1.5 hover:bg-accent" aria-label={m.common_close()} onclick={() => closePeek(true)}><XIcon class="size-4" /></button>
				</div>
			</div>
			<div class="flex min-h-0 flex-1">
			<div class="min-w-0 flex-1 overflow-y-auto">
			<div class="space-y-4 p-5 {peekMode === 'full' ? 'mx-auto w-full max-w-3xl' : ''}">
				<input
					class="w-full bg-transparent text-xl font-semibold outline-none"
					aria-label={m.wi_col_title()}
					value={peeked.title}
					disabled={!canEdit}
					onchange={(e) => update(peeked, { title: e.currentTarget.value })}
				/>
				<div class="flex flex-wrap items-center gap-1.5 text-xs" data-testid="peek-chips">
					<span class="flex h-6 items-center gap-1.5 rounded-md border px-2"><span class="size-2.5 rounded-full" style="background:{stateOf(peeked.state_id)?.color || '#a1a1aa'}"></span>{stateOf(peeked.state_id)?.name}</span>
					<span class="flex h-6 items-center gap-1.5 rounded-md border px-2 {priorityClass[peeked.priority]}"><PriorityIcon priority={peeked.priority} class="size-3.5" />{priorityLabel[peeked.priority]}</span>
					{#if peeked.due_date}<span class="flex h-6 items-center gap-1.5 rounded-md border px-2 {isOverdue(peeked) ? 'border-red-300 text-red-700 dark:text-red-400' : 'text-muted-foreground'}"><CalendarIcon class="size-3.5" />{formatDate(peeked.due_date)}</span>{/if}
					{#each peeked.assignee_ids as id (id)}
						<span class="flex h-6 items-center gap-1.5 rounded-md border pr-2 pl-0.5"><span class="grid size-5 place-items-center rounded-full bg-muted text-[9px] font-medium" aria-hidden="true">{initials(personName(id) || '?')}</span>{personName(id) || '?'}</span>
					{/each}
				</div>
				<div class="flex items-center justify-between gap-2">
					{#if canEdit}
						<div class="flex items-center gap-1">
						<Popover.Root bind:open={templateOpen} onOpenChange={(opened) => { if (opened) { templateQuery = ''; loadItemTemplates(); } }}>
							<Popover.Trigger class="flex h-7 items-center gap-1.5 rounded-md px-2 text-xs text-muted-foreground hover:bg-accent" data-testid="peek-template">
								<LayersIcon class="size-4" aria-hidden="true" />{m.pg_insert_template()}
							</Popover.Trigger>
							<Popover.Content align="start" class="w-64 p-2">
								<label class="relative block">
									<SearchIcon class="pointer-events-none absolute top-2 left-2 size-4 text-muted-foreground" aria-hidden="true" />
									<input class="h-8 w-full rounded-md border bg-transparent pr-2 pl-8 text-sm" placeholder={m.pg_template_search()} aria-label={m.pg_template_search()} bind:value={templateQuery} data-testid="peek-template-search" />
								</label>
								<ul class="mt-2 max-h-64 overflow-y-auto">
									{#each shownTemplates as template (template.id)}
										<li><button type="button" class="w-full rounded-md px-2 py-1.5 text-start text-sm hover:bg-accent" onclick={() => { insertItemTemplate(template); templateOpen = false; }}>{template.name}</button></li>
									{:else}
										<li class="px-2 py-1.5 text-sm text-muted-foreground">{m.tp_none()}</li>
									{/each}
								</ul>
							</Popover.Content>
						</Popover.Root>
						<button class="flex h-7 items-center gap-1.5 rounded-md px-2 text-xs text-muted-foreground hover:bg-accent" aria-pressed={aiOpen} onclick={() => (aiOpen = !aiOpen)} data-testid="peek-ai"><SparklesIcon class="size-4" aria-hidden="true" />{m.ai_compose_button()}</button>
						</div>
					{:else}<span></span>{/if}
					<button class="rounded-md px-2 py-0.5 text-xs text-muted-foreground hover:bg-accent" aria-pressed={descPreview} onclick={() => (descPreview = !descPreview)}>{descPreview ? m.tb_edit() : m.tb_preview()}</button>
				</div>
				{#if aiOpen && canEdit}<AiCompose {slug} oncancel={() => (aiOpen = false)} onwrite={(text) => { peekEditor?.appendMarkdown(text); descPreview = false; aiOpen = false; }} />{/if}
				{#if descPreview}<MarkdownView text={peeked.description} class="min-h-24 rounded-md border p-3" />{/if}
				{#key peeked.id}
					<div class={descPreview ? 'hidden' : 'min-h-24 rounded-md border p-3'}>
						<DocumentEditor bind:this={peekEditor} toolbar compact label={m.wi_description()} placeholder={m.wi_description_placeholder()} value={peeked.description} disabled={!canEdit} files={peekFiles?.loaded ? peekFiles.items : undefined} onfiles={dropIntoDescription}
							onchange={async (text) => {
								const store = peekFiles;
								await update(peeked!, { description: text });
								void store?.load(); // saving the text can remove files its links no longer point to
							}} />
						{#if peekFiles}<UploadProgress live={false} uploading={peekFiles.uploading} />{/if}
					</div>
				{/key}
				{#key peeked.id}<ItemCriteria {slug} {ref} seq={peeked.sequence} {canEdit} changed={(total, done) => { const id = peeked?.id; if (id) items = items.map((i) => (i.id === id && (i.criteria_total !== total || i.criteria_done !== done) ? { ...i, criteria_total: total, criteria_done: done } : i)); }} />{/key}
				{#key peeked.id}<ReactionBar {slug} {ref} seq={peeked.sequence} canReact={project?.role !== 'viewer'} />{/key}
				{#if !split}
				<section class="space-y-3">
					<button class="flex items-center gap-1 text-sm font-medium" aria-expanded={propsOpen} aria-controls="peek-props" onclick={() => (propsOpen = !propsOpen)}>
						<ChevronIcon class="size-4 transition-transform {propsOpen ? 'rotate-90' : ''}" /> {m.peek_properties()}
					</button>
					<div id="peek-props" hidden={!propsOpen}>{@render propertyFields(peeked)}</div>
				</section>
				{/if}
				<ItemPeople part={split ? 'rest' : 'all'} {slug} {ref} item={peeked} {items} {canEdit} {update} {open} created={(c) => (items = [c, ...items])} moved={(r) => ((items = items.filter((i) => !r.moved.some((x) => x.work_item.id === i.id))), closePeek(), toast.success(m.move_done({ identifier: r.work_item.identifier })))} />
				<ItemFiles {slug} {ref} seq={peeked.sequence} {canEdit} />
				<ItemExtras part={split ? 'main' : 'all'} {slug} {ref} seq={peeked.sequence} identifier={peeked.identifier} {canEdit} canComment={project?.role !== 'viewer'} />
				{#key peeked.id}<ItemPrs {slug} {ref} seq={peeked.sequence} /><ItemAi {slug} {ref} seq={peeked.sequence} />{/key}
				{#if project?.features?.time}{#key peeked.id}<ItemTime {slug} {ref} seq={peeked.sequence} canEdit={project?.role !== 'viewer'} />{/key}{/if}
				{#if !split && project?.features?.pages !== false}{#key peeked.id}<ItemPages {slug} {ref} seq={peeked.sequence} {canEdit} />{/key}{/if}
				<ItemEngage part={split ? 'activity' : 'all'} {slug} {ref} seq={peeked.sequence} {canEdit} />
			</div>
			</div>
			{#if split}
				<div class="w-80 shrink-0 space-y-5 overflow-y-auto overflow-x-hidden border-l bg-muted/30 p-4" data-testid="peek-sidebar" role="complementary" aria-label={m.peek_properties()}>
					<h3 class="text-sm font-medium">{m.peek_properties()}</h3>
					{@render propertyFields(peeked)}
					{#key peeked.id}<ItemPeople part="assignees" {slug} {ref} item={peeked} {items} {canEdit} {update} {open} created={(c) => (items = [c, ...items])} moved={() => {}} />{/key}
					{#key peeked.id}
						<ItemExtras part="sidebar" {slug} {ref} seq={peeked.sequence} identifier={peeked.identifier} {canEdit} canComment={project?.role !== 'viewer'} />
						{#if project?.features?.pages !== false}<ItemPages {slug} {ref} seq={peeked.sequence} {canEdit} />{/if}
						<ItemEngage part="links" {slug} {ref} seq={peeked.sequence} {canEdit} />
					{/key}
				</div>
			{/if}
			</div>
		</aside>
	{/if}
</div>

{#snippet propertyFields(peeked: WorkItem)}
	<div class="space-y-4">
		<dl class="grid grid-cols-[7rem_1fr] items-center gap-y-3 text-sm">
				<dt class="text-muted-foreground">{m.wi_col_state()}</dt>
				<dd>
					<PillPicker label={m.wi_col_state()} disabled={!canEdit} value={peeked.state_id} options={states.map((x) => ({ value: x.id, label: x.name, color: x.color || '#a1a1aa' }))} onchange={(v) => update(peeked!, { state_id: v }, { completed: states.find((x) => x.id === v)?.state_group === 'completed' })} />
				</dd>
				<dt class="text-muted-foreground">{m.wi_col_priority()}</dt>
				<dd>
					<PillPicker label={m.wi_col_priority()} disabled={!canEdit} value={peeked.priority} options={priorityOptions} onchange={(v) => update(peeked!, { priority: v as WorkItem['priority'] })} />
				</dd>
				{#if types.length}
					<dt class="text-muted-foreground">{m.type_label()}</dt>
					<dd>
						<select class="h-8 rounded-md border bg-background px-2 text-sm" aria-label={m.type_label()} disabled={!canEdit} value={peeked.type_id ?? ''} onchange={(e) => update(peeked, { type_id: e.currentTarget.value || null }, { type_id: e.currentTarget.value || null })}>
							<option value="">{m.type_none()}</option>
							{#each types as t (t.id)}<option value={t.id}>{t.icon} {t.name}</option>{/each}
						</select>
					</dd>
				{/if}
				{#if estimate.kind}
					<dt class="text-muted-foreground">{m.est_label()}</dt>
					<dd>
						<select class="h-8 rounded-md border bg-background px-2 text-sm" aria-label={m.est_label()} disabled={!canEdit} value={peeked.estimate_point_id ?? ''} onchange={(e) => update(peeked, { estimate_point_id: e.currentTarget.value || null }, { estimate_point_id: e.currentTarget.value || null })}>
							<option value="">{m.est_none()}</option>
							{#each estimate.points as p (p.id)}<option value={p.id}>{p.label}</option>{/each}
						</select>
					</dd>
				{/if}
				{#if cycles.length}
					<dt class="text-muted-foreground">{project?.feature_labels?.cycles || m.wi_cycle()}</dt>
					<dd>
						<PillPicker label={m.wi_cycle()} disabled={!canEdit} value={peeked.cycle_id ?? ''} options={[{ value: '', label: m.wi_none_option() }, ...cycles.map((x) => ({ value: x.id, label: x.name }))]} onchange={(v) => setCycle(peeked!, v)} />
					</dd>
				{/if}
			</dl>
			<div class="grid gap-3 text-sm {split ? 'grid-cols-1' : 'grid-cols-2'}">
				<div class="space-y-1.5">
					<label for="peek-start" class="text-muted-foreground">{m.wi_col_start()}</label>
					<DatePicker id="peek-start" class="block h-8 w-full rounded-md border bg-background px-2 text-sm" disabled={!canEdit} value={peeked.start_date ?? ''} onpick={(value) => update(peeked!, { start_date: value || null })} />
				</div>
				<div class="space-y-1.5">
					<label for="peek-due" class="text-muted-foreground">{m.wi_col_due()}</label>
					<DatePicker id="peek-due" class="block h-8 w-full rounded-md border bg-background px-2 text-sm" disabled={!canEdit} value={peeked.due_date ?? ''} onpick={(value) => update(peeked!, { due_date: value || null })} />
				</div>
			</div>
	</div>
{/snippet}

<svelte:head>
	<title>{m.title_work_items()}</title>
</svelte:head>
