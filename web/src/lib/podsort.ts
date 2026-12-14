// The pods table's order: a header click sorts by its column, the other
// direction on a second click; the choice is kept in localStorage.
import type { Pod } from './pods';
import { loadSort, nextSort, saveSort, sortRows, type SortDirection, type SortSpec, type TableSort } from './tablesort';

export type PodSortColumn = 'name' | 'description' | 'phase' | 'node' | 'age' | 'cpu' | 'memory' | 'ready' | 'restarts';
export type PodSortDirection = SortDirection;
export type PodSort = TableSort<PodSortColumn>;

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

const SPEC: SortSpec<PodSortColumn> = {
	columns: POD_COLUMNS.map((c) => c.column),
	// Largest first; the oldest first for age.
	largestFirst: ['age', 'cpu', 'memory', 'ready', 'restarts'],
	fallback: DEFAULT_POD_SORT,
	storageKey: POD_SORT_STORAGE_KEY
};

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

/** pods sorted by sort; ties keep the names' order, whatever the direction. */
export function sortPods(pods: readonly Pod[], sort: PodSort): Pod[] {
	return sortRows(pods, sort, sortValue, (p) => p.name);
}

/** The sort after a click on column's header: the other direction on the
 * sorted column; a new column starts ascending (text) or largest first
 * (figures, the oldest first for age). */
export function nextPodSort(sort: PodSort, column: PodSortColumn): PodSort {
	return nextSort(SPEC, sort, column);
}

/** The owner's sort in store; the default when unset, malformed or unreadable. */
export function loadPodSort(store: Storage | undefined): PodSort {
	return loadSort(SPEC, store);
}

/** Keeps sort in store; a store that refuses (full, disabled) keeps it for this page only. */
export function savePodSort(store: Storage | undefined, sort: PodSort) {
	saveSort(SPEC, store, sort);
}
