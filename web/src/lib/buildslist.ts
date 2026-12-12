// The builds page's list view: every build of fonderie's snapshot in one
// table, and the owner's choice between it and the queues, kept in
// localStorage.
import type { Build, BuildQueue } from './builds';
import { orderQueues } from './buildsview';

/** The builds page's views: a card per queue, or one table of every build. */
export type BuildsView = 'queues' | 'list';

export const BUILDS_VIEWS: readonly BuildsView[] = ['queues', 'list'];

export const BUILDS_VIEW_LABELS: Readonly<Record<BuildsView, string>> = {
	queues: 'Queues',
	list: 'List'
};

/** The view before the owner picks one. */
export const DEFAULT_BUILDS_VIEW: BuildsView = 'queues';

/** The localStorage key of the owner's BuildsView. */
export const BUILDS_VIEW_STORAGE_KEY = 'gordon.builds.view';

/** The owner's view in store; the default when unset, unknown or unreadable. */
export function loadBuildsView(store: Storage | undefined): BuildsView {
	let value: string | null = null;
	try {
		value = store?.getItem(BUILDS_VIEW_STORAGE_KEY) ?? null;
	} catch {
		return DEFAULT_BUILDS_VIEW;
	}
	return (BUILDS_VIEWS as readonly string[]).includes(value ?? '') ? (value as BuildsView) : DEFAULT_BUILDS_VIEW;
}

/** Keeps view in store; a store that refuses (full, disabled) keeps it for this page only. */
export function saveBuildsView(store: Storage | undefined, view: BuildsView) {
	try {
		store?.setItem(BUILDS_VIEW_STORAGE_KEY, view);
	} catch {
		// The choice still applies to the page.
	}
}

/** Where a build stands in its queue. */
export type BuildPlace = 'running' | 'pending' | 'recent';

/** One row of the list: a build and where it stands. */
export interface BuildListRow {
	build: Build;
	place: BuildPlace;
}

/** When a finished build finished, for the list's order; a build without the time sorts last. */
function finishedMs(b: Build): number {
	const at = b.finishedAt ? Date.parse(b.finishedAt) : NaN;
	return Number.isNaN(at) ? -Infinity : at;
}

/** Every build of the queues: the running ones, then the pending ones
 * (each in the queue cards' order, pending in start order), then the
 * recent ones, most recently finished first across queues. */
export function listBuilds(queues: readonly BuildQueue[]): BuildListRow[] {
	const ordered = orderQueues(queues);
	const running = ordered.flatMap((q) => (q.running ? [{ build: q.running, place: 'running' as const }] : []));
	const pending = ordered.flatMap((q) => q.pending.map((build) => ({ build, place: 'pending' as const })));
	const recent = ordered
		.flatMap((q) => q.finished)
		.map((build, i) => ({ build, i }))
		.sort((a, b) => finishedMs(b.build) - finishedMs(a.build) || a.i - b.i)
		.map(({ build }) => ({ build, place: 'recent' as const }));
	return [...running, ...pending, ...recent];
}
