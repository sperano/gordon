// The pods table's order: a header click sorts by its column, the other
// direction on a second click; the choice is kept in localStorage.
import type { Pod } from './pods';

export type PodSortColumn = 'name' | 'description' | 'phase' | 'node' | 'age' | 'cpu' | 'memory' | 'ready' | 'restarts';
export type PodSortDirection = 'asc' | 'desc';

export interface PodSort {
	column: PodSortColumn;
	direction: PodSortDirection;
}

/** The pods table's columns, in order, with their headers. */
export const POD_COLUMNS: readonly {
	column: PodSortColumn;
	label: string;
	num: boolean;
}[] = [
	{ column: 'name', label: 'Name', num: false },
	{ column: 'description', label: 'Description', num: false },
	{ column: 'phase', label: 'Phase', num: false },
	{ column: 'node', label: 'Node', num: false },
	{ column: 'age', label: 'Age', num: false },
	{ column: 'cpu', label: 'CPU', num: true },
	{ column: 'memory', label: 'Memory', num: true },
	{ column: 'ready', label: 'Ready', num: true },
	{ column: 'restarts', label: 'Restarts', num: true }
];

/** The order Gordon lists the pods in: by name. */
export const DEFAULT_POD_SORT: PodSort = { column: 'name', direction: 'asc' };

/** The localStorage key of the owner's sort (JSON PodSort). */
export const POD_SORT_STORAGE_KEY = 'gordon.pods.sort';

/** The columns a first click sorts largest first (the oldest first for age). */
const LARGEST_FIRST: readonly PodSortColumn[] = ['age', 'cpu', 'memory', 'ready', 'restarts'];

/** A pod without a usage reading sorts below every pod with one. */
const NO_USAGE = -1;

/** A pod's value in column, for comparing: numbers for figures and ages, lowercase text otherwise. */
function sortValue(p: Pod, column: PodSortColumn): number | string {
	switch (column) {
		case 'name':
			return p.name.toLowerCase();
		case 'description':
			return p.description.toLowerCase();
		case 'phase':
			return p.phase.toLowerCase();
		case 'node':
			return p.node.toLowerCase();
		case 'age':
			// Older is larger: the negated start time.
			return -Date.parse(p.startedAt ?? p.createdAt);
		case 'cpu':
			return p.usage?.cpuMillis ?? NO_USAGE;
		case 'memory':
			return p.usage?.memoryBytes ?? NO_USAGE;
		case 'ready':
			return p.containers === 0 ? 0 : p.ready / p.containers;
		case 'restarts':
			return p.restarts;
	}
}

function compare(a: number | string, b: number | string): number {
	if (typeof a === 'number' && typeof b === 'number') {
		return a - b;
	}
	return String(a).localeCompare(String(b));
}

/** pods sorted by sort; ties keep the names' order, whatever the direction. */
export function sortPods(pods: readonly Pod[], sort: PodSort): Pod[] {
	const sign = sort.direction === 'asc' ? 1 : -1;
	return [...pods].sort(
		(a, b) => sign * compare(sortValue(a, sort.column), sortValue(b, sort.column)) || compare(a.name, b.name)
	);
}

/** The sort after a click on column's header: the other direction on the
 * sorted column; a new column starts ascending (text) or largest first
 * (figures, the oldest first for age). */
export function nextPodSort(sort: PodSort, column: PodSortColumn): PodSort {
	if (sort.column === column) {
		return { column, direction: sort.direction === 'asc' ? 'desc' : 'asc' };
	}
	return { column, direction: LARGEST_FIRST.includes(column) ? 'desc' : 'asc' };
}

function isPodSort(v: unknown): v is PodSort {
	if (typeof v !== 'object' || v === null) {
		return false;
	}
	const { column, direction } = v as Record<string, unknown>;
	return POD_COLUMNS.some((c) => c.column === column) && (direction === 'asc' || direction === 'desc');
}

/** The owner's sort in store; the default when unset, malformed or unreadable. */
export function loadPodSort(store: Storage | undefined): PodSort {
	try {
		const v: unknown = JSON.parse(store?.getItem(POD_SORT_STORAGE_KEY) ?? 'null');
		return isPodSort(v) ? { column: v.column, direction: v.direction } : DEFAULT_POD_SORT;
	} catch {
		return DEFAULT_POD_SORT;
	}
}

/** Keeps sort in store; a store that refuses (full, disabled) keeps it for this page only. */
export function savePodSort(store: Storage | undefined, sort: PodSort) {
	try {
		store?.setItem(POD_SORT_STORAGE_KEY, JSON.stringify(sort));
	} catch {
		// The choice still applies to the page.
	}
}
