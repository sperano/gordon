// The navigation's project list: every project with tasks, each linking
// to its board, the way Vikunja's sidebar lists its projects.
import { graphql, type Fetch } from './api';
import type { Route } from './route';

export const PROJECTS_QUERY = `query Projects { projects }`;

/** Reads every project with tasks, sorted by name. */
export async function loadProjects(fetchFn: Fetch): Promise<string[]> {
	return (await graphql<{ projects: string[] }>(fetchFn, PROJECTS_QUERY)).projects;
}

/** The project whose board or list route shows; null on every other
 * page, the every-project board and list included. */
export function boardProject(route: Route): string | null {
	return route.page === 'board' || route.page === 'list' ? route.project : null;
}
