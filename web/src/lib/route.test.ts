import { describe, expect, it } from 'vitest';
import { routeOf } from './route';

describe('routeOf', () => {
	it.each(['/', '/inbox', '/inbox/'])('shows the inbox at %s', (path) => {
		expect(routeOf(path)).toEqual({ page: 'inbox' });
	});

	it.each([
		['/tasks/132', '132'],
		['/tasks/7/', '7']
	])('shows the task of %s', (path, id) => {
		expect(routeOf(path)).toEqual({ page: 'task', id });
	});

	it.each([
		['/tasks/132/graph', '132'],
		['/tasks/7/graph/', '7']
	])('shows the parent page of %s', (path, id) => {
		expect(routeOf(path)).toEqual({ page: 'graph', id });
	});

	it.each([
		['/tasks/132/history', 'history', '132'],
		['/tasks/7/history/', 'history', '7'],
		['/tasks/132/cost', 'cost', '132'],
		['/tasks/7/cost/', 'cost', '7']
	])('shows the tab of %s', (path, page, id) => {
		expect(routeOf(path)).toEqual({ page, id });
	});

	it.each([
		['/vikunja/tasks/42', 42],
		['/vikunja/tasks/7/', 7]
	])('shows the Vikunja redirect of %s', (path, vikunjaId) => {
		expect(routeOf(path)).toEqual({ page: 'vikunja', vikunjaId });
	});

	it.each(['/vikunja/tasks/0', '/vikunja/tasks/-1', '/vikunja/tasks/abc', '/vikunja/tasks/01', '/vikunja/tasks/', '/vikunja/tasks/1/x', '/vikunja/tasks/99999999999999999999'])(
		'does not route %s',
		(path) => {
			expect(routeOf(path)).toEqual({ page: 'not-found' });
		}
	);

	it.each([
		['/board', null],
		['/board/', null],
		['/board/gordon', 'gordon'],
		['/board/gordon/', 'gordon'],
		['/board/a%20b', 'a b']
	])('shows the board of %s', (path, project) => {
		expect(routeOf(path)).toEqual({ page: 'board', project });
	});

	it.each(['/tasks/', '/tasks/abc', '/tasks/1/x', '/tasks/abc/graph', '/tasks/1/graph/x', '/tasks/abc/history', '/tasks/1/history/x', '/tasks/abc/cost', '/tasks/1/costs', '/board/a/b', '/board/%E0', '/boards', '/inboxes'])('has no page at %s', (path) => {
		expect(routeOf(path)).toEqual({ page: 'not-found' });
	});
});
