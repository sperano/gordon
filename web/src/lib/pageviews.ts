// The web app's page views, counted for the usage report (the
// recordPageView mutation): one per page the app opens, by route pattern
// alone (route.ts patternOf), never an id, a query, a click or a timing.
import { graphql, type Fetch } from './api';

export const PAGE_VIEW_MUTATION = `mutation RecordPageView($route: String!) {
  recordPageView(route: $route)
}`;

/** Counts a view of the page of route pattern pattern. A failed count is
 * dropped: the page works the same without it. */
export async function recordPageView(fetchFn: Fetch, pattern: string): Promise<void> {
	try {
		await graphql<{ recordPageView: boolean }>(fetchFn, PAGE_VIEW_MUTATION, { route: pattern });
	} catch {
		// Usage counting never surfaces an error to the owner.
	}
}
