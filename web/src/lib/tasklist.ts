// The list page's data: the board's tasks as one table, with the owner's
// choice of columns, sort and closed tasks kept in localStorage.
import { boardTasks, parentsByTask, pullRequestsByTask, type Board, type BoardParentTask } from './board';
import { modeLabel } from './inbox';
import { taskNumber } from './tasknumber';
import type { PullRequest, TaskStatus, TaskSummary } from './thread';

/** The table's columns, in the order they are drawn. */
export const LIST_COLUMNS = [
	'id',
	'title',
	'project',
	'status',
	'mode',
	'agent',
	'effort',
	'parent',
	'flags',
	'created',
	'updated'
] as const;
export type ListColumn = (typeof LIST_COLUMNS)[number];

/** Each column's header. */
export const COLUMN_LABELS: Record<ListColumn, string> = {
	id: '#',
	title: 'Title',
	project: 'Project',
	status: 'Status',
	mode: 'Mode',
	agent: 'Agent',
	effort: 'Effort',
	parent: 'Parent',
	flags: 'Flags',
	created: 'Created',
	updated: 'Updated'
};

/** The columns a header click sorts by (flags has no order). */
export type SortColumn = Exclude<ListColumn, 'flags'>;
export type SortDirection = 'asc' | 'desc';

export interface ListSort {
	column: SortColumn;
	direction: SortDirection;
}

/** What the owner chose of the table, kept across loads. */
export interface ListPrefs {
	/** The columns shown, in LIST_COLUMNS order; title is always one. */
	columns: ListColumn[];
	sort: ListSort;
	/** Whether done and won't do tasks are listed. */
	showClosed: boolean;
}

/** The table before the owner changes it: most recently changed first, closed tasks hidden. */
export const DEFAULT_PREFS: ListPrefs = {
	columns: ['id', 'title', 'project', 'status', 'mode', 'agent', 'parent', 'flags', 'updated'],
	sort: { column: 'updated', direction: 'desc' },
	showClosed: false
};

/** The localStorage key of the owner's ListPrefs (JSON). */
export const LIST_STORAGE_KEY = 'gordon.list';

/** The statuses whose tasks are closed: listed only when showClosed. */
const CLOSED: TaskStatus[] = ['DONE', 'WONT_DO'];

/** The statuses in their board order, for sorting by status. */
const STATUS_ORDER: TaskStatus[] = [
	'BACKLOG',
	'QUEUED',
	'RUNNING',
	'WAITING_ON_YOU',
	'REVIEW',
	'READY_TO_MERGE',
	'DONE',
	'WONT_DO'
];

/** One row of the table: a task, its parent (the board's, the lowest-id
 * one) and its agent pull requests, the highest number first. */
export interface ListRow {
	task: TaskSummary;
	parent: BoardParentTask | undefined;
	pullRequests: PullRequest[];
}

/** Every task of the board with its parent and pull requests, in column order. */
export function rowsOf(board: Board): ListRow[] {
	const parents = parentsByTask(board);
	const pullRequests = pullRequestsByTask(board);
	return boardTasks(board).map((task) => ({
		task,
		parent: parents.get(task.id),
		pullRequests: pullRequests.get(task.id) ?? []
	}));
}

/** Whether a row shows under filter (its title, or its #id, ignoring case), the closed choice and tag (a tag's name the task carries; '' for any). */
export function rowShows(row: ListRow, filter: string, showClosed: boolean, tag = ''): boolean {
	if (!showClosed && CLOSED.includes(row.task.status)) {
		return false;
	}
	if (tag !== '' && !(row.task.tags ?? []).some((t) => t.name === tag)) {
		return false;
	}
	const needle = filter.trim().toLowerCase();
	if (needle === '') {
		return true;
	}
	return row.task.title.toLowerCase().includes(needle) || taskNumber(row.task).includes(needle);
}

/** A row's value in column, for comparing: numbers for ids, statuses and times, text otherwise ('' sorts first). */
function sortValue(row: ListRow, column: SortColumn): number | string {
	const t = row.task;
	switch (column) {
		case 'id':
			return shownNumber(t);
		case 'status':
			return STATUS_ORDER.indexOf(t.status);
		case 'created':
			return Date.parse(t.createdAt);
		case 'updated':
			return Date.parse(t.updatedAt);
		case 'title':
			return t.title.toLowerCase();
		case 'project':
			return t.project.toLowerCase();
		case 'mode':
			return modeLabel(t.mode);
		case 'agent':
			return t.agent ?? '';
		case 'effort':
			return t.effort ?? '';
		case 'parent':
			return row.parent?.title.toLowerCase() ?? '';
	}
}

function compare(a: number | string, b: number | string): number {
	if (typeof a === 'number' && typeof b === 'number') {
		return a - b;
	}
	return String(a).localeCompare(String(b));
}

/** A task's number as taskNumber shows it: its Gordon id. */
function shownNumber(t: TaskSummary): number {
	return Number(t.id);
}

/** rows sorted by sort; ties keep the shown number's order, lowest first, whatever the direction. */
export function sortRows(rows: ListRow[], sort: ListSort): ListRow[] {
	const sign = sort.direction === 'asc' ? 1 : -1;
	return [...rows].sort(
		(a, b) =>
			sign * compare(sortValue(a, sort.column), sortValue(b, sort.column)) || shownNumber(a.task) - shownNumber(b.task)
	);
}

/** The sort after a click on column's header: the other direction on the
 * sorted column; a new column starts ascending (text, ids, status) or most
 * recent first (times). */
export function nextSort(sort: ListSort, column: SortColumn): ListSort {
	if (sort.column === column) {
		return { column, direction: sort.direction === 'asc' ? 'desc' : 'asc' };
	}
	return {
		column,
		direction: column === 'created' || column === 'updated' ? 'desc' : 'asc'
	};
}

/** The tasks of the statuses listed that the board did not read
 * (a column holds only its most recently changed tasks). */
export function unlisted(board: Board, showClosed: boolean): number {
	return board.columns
		.filter((c) => showClosed || !CLOSED.includes(c.status))
		.reduce(
			(n, c) => n + c.total - c.tasks.length,
			[board.needsApproval, board.planningLane, board.blocked].reduce((n, lane) => n + lane.total - lane.tasks.length, 0)
		);
}

/** columns with column shown or hidden, in LIST_COLUMNS order; title stays. */
export function toggleColumn(columns: ListColumn[], column: ListColumn, shown: boolean): ListColumn[] {
	if (column === 'title') {
		return columns;
	}
	return LIST_COLUMNS.filter((c) => (c === column ? shown : columns.includes(c)));
}

/** The prefs stored as JSON, each part that is missing or malformed taken from DEFAULT_PREFS. */
export function parsePrefs(stored: string | null): ListPrefs {
	let raw: unknown;
	try {
		raw = stored === null ? null : JSON.parse(stored);
	} catch {
		raw = null;
	}
	const o = (typeof raw === 'object' && raw !== null ? raw : {}) as Record<string, unknown>;
	return {
		columns: parseColumns(o.columns),
		sort: parseSort(o.sort),
		showClosed: typeof o.showClosed === 'boolean' ? o.showClosed : DEFAULT_PREFS.showClosed
	};
}

function parseColumns(v: unknown): ListColumn[] {
	if (!Array.isArray(v)) {
		return DEFAULT_PREFS.columns;
	}
	return LIST_COLUMNS.filter((c) => c === 'title' || v.includes(c));
}

function parseSort(v: unknown): ListSort {
	const s = (typeof v === 'object' && v !== null ? v : {}) as Record<string, unknown>;
	const column = LIST_COLUMNS.find((c) => c !== 'flags' && c === s.column) as SortColumn | undefined;
	if (column === undefined || (s.direction !== 'asc' && s.direction !== 'desc')) {
		return DEFAULT_PREFS.sort;
	}
	return { column, direction: s.direction };
}

/** The owner's prefs from store (the defaults without one, or where reading throws). */
export function loadPrefs(store: Storage | undefined): ListPrefs {
	try {
		return parsePrefs(store?.getItem(LIST_STORAGE_KEY) ?? null);
	} catch {
		return DEFAULT_PREFS;
	}
}

/** Keeps prefs in store; a store that refuses (full, disabled) keeps them for this page only. */
export function savePrefs(store: Storage | undefined, prefs: ListPrefs) {
	try {
		store?.setItem(LIST_STORAGE_KEY, JSON.stringify(prefs));
	} catch {
		// The choice still applies to the page.
	}
}

/** The list page of project (every project's for null). */
export function listHref(project: string | null): string {
	return project === null ? '/list' : `/list/${encodeURIComponent(project)}`;
}
