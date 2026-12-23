import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { patternOf, routeOf } from './route';

// Vitest runs from web/: the server's list of the patterns it counts.
const ROUTES_PATH = '../internal/pageview/routes.json';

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

	it.each(['/new', '/new/'])('shows the new-task form at %s', (path) => {
		expect(routeOf(path)).toEqual({ page: 'new' });
	});

	it('has no page under /new', () => {
		expect(routeOf('/new/task')).toEqual({ page: 'not-found' });
	});

	it.each(['/vikunja/tasks/42', '/vikunja/tasks/7/', '/vikunja/tasks/'])('does not route %s', (path) => {
		expect(routeOf(path)).toEqual({ page: 'not-found' });
	});

	it.each([
		['/board', null],
		['/board/', null],
		['/board/gordon', 'gordon'],
		['/board/gordon/', 'gordon'],
		['/board/a%20b', 'a b']
	])('shows the board of %s', (path, project) => {
		expect(routeOf(path)).toEqual({ page: 'board', project });
	});

	it.each([
		['/list', null],
		['/list/', null],
		['/list/gordon', 'gordon'],
		['/list/gordon/', 'gordon'],
		['/list/a%20b', 'a b']
	])('shows the task list of %s', (path, project) => {
		expect(routeOf(path)).toEqual({ page: 'list', project });
	});

	it.each([
		['/settings', null],
		['/settings/', null],
		['/settings/gordon', 'gordon'],
		['/settings/gordon/', 'gordon'],
		['/settings/a%20b', 'a b']
	])('shows the settings of %s', (path, project) => {
		expect(routeOf(path)).toEqual({ page: 'settings', project });
	});

	it.each(['/pods', '/pods/'])('shows the pods at %s', (path) => {
		expect(routeOf(path)).toEqual({ page: 'pods' });
	});

	it.each(['/builds', '/builds/'])('shows the builds at %s', (path) => {
		expect(routeOf(path)).toEqual({ page: 'builds' });
	});

	it.each(['/help', '/help/'])('shows the help page at %s', (path) => {
		expect(routeOf(path)).toEqual({ page: 'help' });
	});

	it.each(['/chat', '/chat/'])('shows the global chat at %s', (path) => {
		expect(routeOf(path)).toEqual({ page: 'chat', project: null });
	});

	it.each([
		['/chat/gordon', 'gordon'],
		['/chat/gordon/', 'gordon'],
		['/chat/a%20b', 'a b']
	])("shows a project's chat at %s", (path, project) => {
		expect(routeOf(path)).toEqual({ page: 'chat', project });
	});

	it('has no page past a project under /chat, nor for a name that does not decode', () => {
		expect(routeOf('/chat/gordon/1')).toEqual({ page: 'not-found' });
		expect(routeOf('/chat/%E0%A4%A')).toEqual({ page: 'not-found' });
	});

	it('has no page under /help', () => {
		expect(routeOf('/help/keys')).toEqual({ page: 'not-found' });
	});

	it.each(['/search', '/search/'])('shows the search page at %s', (path) => {
		expect(routeOf(path)).toEqual({ page: 'search' });
	});

	it('does not route below /search', () => {
		expect(routeOf('/search/x')).toEqual({ page: 'not-found' });
	});

	it.each(['/projects/new', '/projects/new/'])('shows the new-project form at %s', (path) => {
		expect(routeOf(path)).toEqual({ page: 'new-project' });
	});

	it.each(['/settings/a/b', '/settings/%E0', '/setting', '/projects', '/projects/new/x', '/projects/gordon'])(
		'has no settings page at %s',
		(path) => {
			expect(routeOf(path)).toEqual({ page: 'not-found' });
		}
	);

	it.each(['/tasks/', '/tasks/abc', '/tasks/1/x', '/tasks/abc/graph', '/tasks/1/graph/x', '/tasks/abc/history', '/tasks/1/history/x', '/tasks/abc/cost', '/tasks/1/costs', '/board/a/b', '/board/%E0', '/list/a/b', '/list/%E0', '/lists', '/boards', '/inboxes', '/builds/x', '/build', '/pods/x', '/pod'])('has no page at %s', (path) => {
		expect(routeOf(path)).toEqual({ page: 'not-found' });
	});
});

describe('patternOf', () => {
	it.each([
		['/', '/inbox'],
		['/inbox/', '/inbox'],
		['/tasks/132', '/tasks/:id'],
		['/tasks/7/', '/tasks/:id'],
		['/tasks/132/graph', '/tasks/:id/graph'],
		['/tasks/132/history/', '/tasks/:id/history'],
		['/tasks/132/cost', '/tasks/:id/cost'],
		['/board', '/board'],
		['/board/gordon', '/board/:project'],
		['/list', '/list'],
		['/list/my%20project', '/list/:project'],
		['/settings', '/settings'],
		['/settings/gordon/', '/settings/:project'],
		['/chat', '/chat'],
		['/chat/puckdb', '/chat/:project'],
		['/new', '/new'],
		['/projects/new', '/projects/new'],
		['/builds', '/builds'],
		['/pods/', '/pods'],
		['/search', '/search'],
		['/help', '/help']
	])('counts %s as %s, its id or project stripped', (path, pattern) => {
		expect(patternOf(routeOf(path))).toBe(pattern);
	});

	it.each(['/nowhere', '/tasks/abc', '/vikunja/tasks/42'])('counts no view of %s, which has no page', (path) => {
		expect(patternOf(routeOf(path))).toBeNull();
	});

	it("names exactly the server's patterns", () => {
		const server: string[] = JSON.parse(readFileSync(ROUTES_PATH, 'utf8'));
		const pages = [
			'/',
			'/tasks/1',
			'/tasks/1/graph',
			'/tasks/1/history',
			'/tasks/1/cost',
			'/board',
			'/board/p',
			'/list',
			'/list/p',
			'/new',
			'/settings',
			'/settings/p',
			'/projects/new',
			'/builds',
			'/pods',
			'/search',
			'/help',
			'/chat',
			'/chat/p'
		];
		const patterns = pages.map((path) => patternOf(routeOf(path)));
		expect([...patterns].sort()).toEqual([...server].sort());
	});
});
