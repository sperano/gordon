// A table sorted by a clicked column header: the other direction on a
// second click, a new column ascending (text) or largest first (figures);
// the choice is kept in localStorage under the table's key.

export type SortDirection = 'asc' | 'desc';

export interface TableSort<C extends string> {
	column: C;
	direction: SortDirection;
}

/** A sortable table's columns, the ones a first click sorts largest first,
 * its order before the owner picks one and where the choice is kept. */
export interface SortSpec<C extends string> {
	columns: readonly C[];
	largestFirst: readonly C[];
	fallback: TableSort<C>;
	storageKey: string;
}

/** Compares two sort values: numbers by value, text by locale. */
export function compareValues(a: number | string, b: number | string): number {
	if (typeof a === 'number' && typeof b === 'number') {
		return a - b;
	}
	return String(a).localeCompare(String(b));
}

/** rows sorted by sort through value; ties by tieBreak's text ascending, whatever the direction. */
export function sortRows<R, C extends string>(
	rows: readonly R[],
	sort: TableSort<C>,
	value: (r: R, column: C) => number | string,
	tieBreak: (r: R) => string
): R[] {
	const sign = sort.direction === 'asc' ? 1 : -1;
	return [...rows].sort(
		(a, b) =>
			sign * compareValues(value(a, sort.column), value(b, sort.column)) || compareValues(tieBreak(a), tieBreak(b))
	);
}

/** The sort after a click on column's header. */
export function nextSort<C extends string>(spec: SortSpec<C>, sort: TableSort<C>, column: C): TableSort<C> {
	if (sort.column === column) {
		return { column, direction: sort.direction === 'asc' ? 'desc' : 'asc' };
	}
	return {
		column,
		direction: spec.largestFirst.includes(column) ? 'desc' : 'asc'
	};
}

function isSort<C extends string>(spec: SortSpec<C>, v: unknown): v is TableSort<C> {
	if (typeof v !== 'object' || v === null) {
		return false;
	}
	const { column, direction } = v as Record<string, unknown>;
	return spec.columns.includes(column as C) && (direction === 'asc' || direction === 'desc');
}

/** The owner's sort in store; the spec's fallback when unset, malformed or unreadable. */
export function loadSort<C extends string>(spec: SortSpec<C>, store: Storage | undefined): TableSort<C> {
	try {
		const v: unknown = JSON.parse(store?.getItem(spec.storageKey) ?? 'null');
		return isSort(spec, v) ? { column: v.column, direction: v.direction } : spec.fallback;
	} catch {
		return spec.fallback;
	}
}

/** Keeps sort in store; a store that refuses (full, disabled) keeps it for this page only. */
export function saveSort<C extends string>(spec: SortSpec<C>, store: Storage | undefined, sort: TableSort<C>) {
	try {
		store?.setItem(spec.storageKey, JSON.stringify(sort));
	} catch {
		// The choice still applies to the page.
	}
}

/** column's aria-sort under sort: none unless it is the sorted column. */
export function ariaSort<C extends string>(sort: TableSort<C>, column: C): 'ascending' | 'descending' | undefined {
	if (column !== sort.column) {
		return undefined;
	}
	return sort.direction === 'asc' ? 'ascending' : 'descending';
}
