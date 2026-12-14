// The pods page's nodes table's order: a header click sorts by its column,
// the other direction on a second click; the choice is kept in localStorage.
import type { NodeStats } from './pods';
import { loadSort, nextSort, saveSort, sortRows, type SortSpec, type TableSort } from './tablesort';

export type NodeSortColumn = 'node' | 'pods' | 'cpu' | 'memory';
export type NodeSort = TableSort<NodeSortColumn>;

/** The nodes table's columns, in order, with their headers. */
export const NODE_COLUMNS: readonly {
	column: NodeSortColumn;
	label: string;
	num: boolean;
}[] = [
	{ column: 'node', label: 'Node', num: false },
	{ column: 'pods', label: 'Pods', num: true },
	{ column: 'cpu', label: 'CPU', num: true },
	{ column: 'memory', label: 'Memory', num: true }
];

/** What the table names a node that holds the pods not scheduled yet (node ""). */
export const UNSCHEDULED = 'unscheduled';

/** The order Gordon lists the nodes in: the most pods first. */
export const DEFAULT_NODE_SORT: NodeSort = {
	column: 'pods',
	direction: 'desc'
};

/** The localStorage key of the owner's sort (JSON NodeSort). */
export const NODE_SORT_STORAGE_KEY = 'gordon.pods.nodeSort';

const SPEC: SortSpec<NodeSortColumn> = {
	columns: NODE_COLUMNS.map((c) => c.column),
	largestFirst: ['pods', 'cpu', 'memory'],
	fallback: DEFAULT_NODE_SORT,
	storageKey: NODE_SORT_STORAGE_KEY
};

/** The name the table shows for n. */
export function nodeLabel(n: NodeStats): string {
	return n.node || UNSCHEDULED;
}

function sortValue(n: NodeStats, column: NodeSortColumn): number | string {
	switch (column) {
		case 'node':
			return nodeLabel(n).toLowerCase();
		case 'pods':
			return n.pods;
		case 'cpu':
			return n.usage.cpuMillis;
		case 'memory':
			return n.usage.memoryBytes;
	}
}

/** nodes sorted by sort; ties by the names shown, ascending whatever the direction. */
export function sortNodes(nodes: readonly NodeStats[], sort: NodeSort): NodeStats[] {
	return sortRows(nodes, sort, sortValue, nodeLabel);
}

/** The sort after a click on column's header: the other direction on the
 * sorted column; a new column starts ascending (the name) or largest first. */
export function nextNodeSort(sort: NodeSort, column: NodeSortColumn): NodeSort {
	return nextSort(SPEC, sort, column);
}

/** The owner's sort in store; the default when unset, malformed or unreadable. */
export function loadNodeSort(store: Storage | undefined): NodeSort {
	return loadSort(SPEC, store);
}

/** Keeps sort in store; a store that refuses (full, disabled) keeps it for this page only. */
export function saveNodeSort(store: Storage | undefined, sort: NodeSort) {
	saveSort(SPEC, store, sort);
}
