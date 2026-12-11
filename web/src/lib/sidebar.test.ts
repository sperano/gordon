import { describe, expect, it } from 'vitest';
import type { Fetch } from './api';
import { routeOf } from './route';
import { boardProject, loadProjects, PROJECTS_QUERY } from './sidebar';
import { projectEntry } from './board.fixture';

describe('loadProjects', () => {
	it('sends the projects query and returns its names', async () => {
		let sent: unknown;
		const fetchFn: Fetch = async (_input, init) => {
			sent = JSON.parse(init.body as string);
			return new Response(JSON.stringify({ data: { projectList: [projectEntry('gordon', { color: 'blue' }), projectEntry('wiki')] } }), { status: 200 });
		};
		expect(await loadProjects(fetchFn)).toEqual([projectEntry('gordon', { color: 'blue' }), projectEntry('wiki')]);
		expect(sent).toEqual({ query: PROJECTS_QUERY, variables: {} });
		expect(PROJECTS_QUERY).toBe('query Projects { projectList { name favorite archived color } }');
	});
});

describe('boardProject', () => {
	it.each([
		['/board/gordon', 'gordon'],
		['/board/a%20b', 'a b'],
		['/board', null],
		['/list/gordon', 'gordon'],
		['/list', null],
		['/settings/gordon', null],
		['/tasks/3', null],
		['/', null]
	])('is the board or list project of %s', (pathname, project) => {
		expect(boardProject(routeOf(pathname))).toBe(project);
	});
});
