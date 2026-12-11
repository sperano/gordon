// The search page's read: searchTasks, the tasks whose title or
// description holds every word typed, or the task of a typed id.
import { graphql, type Fetch } from './api';
import type { TaskStatus } from './thread';

/** The search page's path; its query is in SEARCH_PARAM. */
export const SEARCH_PATH = '/search';
/** The URL parameter holding what was searched. */
export const SEARCH_PARAM = 'q';
/** The API's bound on a query, in bytes. */
export const MAX_SEARCH_BYTES = 200;
/** How many tasks the page shows. */
export const SEARCH_LIMIT = 50;
/** How many tasks the page asks for: one more than it shows, so an answer
 * longer than SEARCH_LIMIT says the list was cut. */
export const SEARCH_ASK = SEARCH_LIMIT + 1;
/** How long typing pauses before the page searches. */
export const SEARCH_PAGE_DEBOUNCE_MS = 250;

export const SEARCH_QUERY = `query SearchTasks($query: String!, $limit: Int) {
  searchTasks(query: $query, limit: $limit) {
    id vikunjaId project title status archived updatedAt
  }
}`;

export interface FoundTask {
	id: string;
	vikunjaId: number | null;
	project: string;
	title: string;
	status: TaskStatus;
	archived: boolean;
	updatedAt: string;
}

/** The first SEARCH_ASK tasks query (trimmed) finds, best first. */
export async function searchTasks(fetchFn: Fetch, query: string): Promise<FoundTask[]> {
	return (await graphql<{ searchTasks: FoundTask[] }>(fetchFn, SEARCH_QUERY, { query: query.trim(), limit: SEARCH_ASK }))
		.searchTasks;
}

/** The search page's address for query: the bare page for a blank one. */
export function searchHref(query: string): string {
	const q = query.trim();
	return q === '' ? SEARCH_PATH : `${SEARCH_PATH}?${new URLSearchParams({ [SEARCH_PARAM]: q })}`;
}

/** The query a page address's search part (location.search) holds; '' for none. */
export function queryOf(search: string): string {
	return new URLSearchParams(search).get(SEARCH_PARAM) ?? '';
}

/** Whether query is within the API's bound. */
export function fitsSearch(query: string): boolean {
	return new TextEncoder().encode(query.trim()).length <= MAX_SEARCH_BYTES;
}
