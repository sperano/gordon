import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import App from './App.svelte';
import type { Fetch } from './lib/api';
import { board, projectEntry, summary } from './lib/board.fixture';
import { account } from './lib/limits.fixture';
import { note } from './lib/notifications.fixture';
import { FakeSource } from './lib/taskstream.fake';
import { entry, thread } from './lib/thread.fixture';

/** No project has a chat, so the shell sends no chat read through fetchFn. */
const loadChatProjects = async (): Promise<string[]> => [];

const EMPTY = { waitingOnYou: [], awaitingApproval: [], readyToMerge: [], review: [], unreadChats: [], accounts: [] };
const loadLimits = async () => ({ accounts: [], github: [] });
const loadProjects = async () => [];

describe('App', () => {
	it('renders the shell with the theme switch and the inbox at /', async () => {
		const load = vi.fn(async () => EMPTY);
		render(App, {
			loadLimits,
			loadProjects: async () => [projectEntry('gordon', { color: 'blue' })],
			pathname: '/',
			load,
			now: () => 0
		});
		await act(() => Promise.resolve());
		const nav = screen.getByRole('navigation', { name: 'Gordon' });
		const brand = nav.querySelector('.brand');
		expect([...(brand?.children ?? [])].map((el) => [el.tagName, el.getAttribute('src'), el.textContent])).toEqual([
			['IMG', 'https://assets.spe.quebec/avatars/gordon-8-bit.png?v=033d2e67386e', ''],
			['SPAN', null, 'gordon']
		]);
		expect(nav.querySelector('fieldset legend')?.textContent).toBe('Theme');
		const inboxLink = screen.getByRole('link', { name: 'Inbox' });
		expect(inboxLink.getAttribute('href')).toBe('/');
		expect(inboxLink.getAttribute('aria-current')).toBe('page');
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('Inbox');
		expect(screen.getByRole('heading', { level: 1 }).querySelector('a')).toBeNull();
		expect(screen.getByRole('main').parentElement?.classList.contains('project-colored')).toBe(false);
		expect(load).toHaveBeenCalledTimes(1);
		expect(screen.getByRole('region', { name: 'Waiting on you' })).toBeTruthy();
	});

	it.each([
		['/tasks/132/graph', ['/tasks/:id/graph']],
		['/board/gordon', ['/board/:project']],
		['/nowhere', []]
	])('counts one view of %s by its route pattern', async (pathname, want) => {
		const recordPageView = vi.fn();
		render(App, { loadLimits, loadProjects, pathname, load: vi.fn(async () => EMPTY), now: () => 0, recordPageView });
		await act(() => Promise.resolve());
		expect(recordPageView.mock.calls).toEqual(want.map((pattern) => [pattern]));
	});

	it.each(['/', '/nowhere'])("shows the accounts' limits in the header of %s", async (pathname) => {
		const limits = vi.fn(async () => ({ accounts: [account()], github: [] }));
		render(App, { loadLimits: limits, loadProjects, pathname, load: vi.fn(async () => EMPTY), now: () => 0 });
		await act(() => new Promise((r) => setTimeout(r, 0)));
		const bar = screen.getByRole('list', { name: 'Account limits' });
		expect(bar.closest('header')).not.toBeNull();
		expect(within(bar).getAllByRole('listitem').map((li) => li.textContent)).toEqual([
			'Claude: limited (weekly)'
		]);
		expect(limits).toHaveBeenCalledTimes(1);
	});

	it("puts the notification bell in the header, and marks the open task's notifications read", async () => {
		const notifications = {
			load: vi.fn(async () => ({ unread: 1, items: [note({ id: '5', task: '132' })] })),
			markRead: vi.fn(async () => 1)
		};
		const alerts = { permission: () => 'unsupported' as const, request: vi.fn(), show: vi.fn() };
		const fetchFn: Fetch = async () => new Response(JSON.stringify({ data: null }), { status: 200 });
		render(App, {
			loadLimits,
			loadProjects: async () => [projectEntry('gordon', { color: 'blue' })],
			pathname: '/tasks/132',
			load: vi.fn(async () => EMPTY),
			now: () => 0,
			fetchFn,
			loadChatProjects,
			notifications,
			alerts
		});
		await act(() => new Promise((r) => setTimeout(r, 0)));
		expect(screen.getByRole('button', { name: 'Notifications, 1 unread' }).closest('header')).not.toBeNull();
		expect(notifications.markRead.mock.calls).toEqual([['5', '132']]);
	});

	it("shows a task's thread through the web API and its stream, without reading the inbox", async () => {
		const load = vi.fn(async () => EMPTY);
		const bodies: { query: string; variables: Record<string, unknown> }[] = [];
		const fetchFn: Fetch = async (_input, init) => {
			bodies.push(JSON.parse(init.body as string));
			const { entries, truncated, ...side } = thread({ entries: [entry(7)] });
			void truncated;
			const { task, ...rest } = side;
			const data = { task: { ...task, ...rest, transcript: { entries, next: null } } };
			return new Response(JSON.stringify({ data }), { status: 200 });
		};
		const sources: FakeSource[] = [];
		render(App, {
			loadLimits,
			loadProjects: async () => [projectEntry('gordon', { color: 'blue' })],
			pathname: '/tasks/132',
			load,
			now: () => 0,
			fetchFn,
			loadChatProjects,
			openSource: (url: string) => {
				const s = new FakeSource(url);
				sources.push(s);
				return s;
			}
		});
		await act(() => new Promise((r) => setTimeout(r, 0)));
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('gordon/Task 132');
		expect(screen.getByRole('heading', { level: 1 }).querySelector('a')?.getAttribute('href')).toBe('/board/gordon');
		expect(screen.getByRole('main').parentElement?.classList.contains('project-colored')).toBe(true);
		expect(screen.getByRole('main').parentElement?.getAttribute('style')).toContain('--color-parent-5');
		const projects = within(screen.getByRole('navigation', { name: 'Gordon' })).getByRole('region', { name: 'Projects' });
		expect(within(projects).getByRole('link', { name: 'gordon' }).getAttribute('aria-current')).toBe('page');
		expect(screen.getByRole('heading', { level: 2 }).textContent).toBe('Add retry');
		expect(bodies.map((b) => b.variables)).toEqual([{ id: '132' }]);
		expect(sources.map((s) => s.url)).toEqual(['/api/tasks/132/events?after=7']);
		expect(screen.getByRole('link', { name: 'Inbox' }).getAttribute('aria-current')).toBeNull();
		expect(load).not.toHaveBeenCalled();
	});

	it.each([
		['/board/vigie', 'vigie/Board', 'vigie'],
		['/board', 'All projects / Board', null]
	])("shows %s's board through the web API and starts a task from its drawer", async (pathname, heading, project) => {
		const load = vi.fn(async () => EMPTY);
		const bodies: { query: string; variables: Record<string, unknown> }[] = [];
		const fetchFn: Fetch = async (_input, init) => {
			const body = JSON.parse(init.body as string);
			bodies.push(body);
			let data: unknown;
			if (body.query.includes('startTask')) {
				data = { startTask: { task: '1', command: 'start', duplicate: false } };
			} else if (body.query.includes('newTaskOptions')) {
				data = { newTaskOptions: [] };
			} else if (body.query.includes('commandOutcome')) {
				data = { commandOutcome: { state: 'RECORDED', unchanged: false, reason: null } };
			} else {
				data = { board: board([summary({ title: 'Plan it' })], [], project), projectList: [projectEntry('vigie')] };
			}
			return new Response(JSON.stringify({ data }), { status: 200 });
		};
		render(App, { loadLimits, loadProjects, pathname, load, now: () => 0, fetchFn, loadChatProjects, newKey: () => 'k' });
		await act(() => new Promise((r) => setTimeout(r, 0)));
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe(heading);
		const nav = screen.getByRole('navigation', { name: 'Gordon' });
		expect(within(nav).getByRole('link', { name: 'Board' }).getAttribute('aria-current')).toBe('page');
		expect(screen.getByRole('link', { name: 'Inbox' }).getAttribute('aria-current')).toBeNull();
		await fireEvent.dragStart(screen.getByRole('link', { name: 'Plan it' }).closest('li')!);
		await fireEvent.drop(screen.getByRole('region', { name: 'running' }));
		await act(() => new Promise((r) => setTimeout(r, 0)));
		// Dragging to running never sends at once: it opens the drawer first.
		expect(bodies.some((b) => b.query.includes('startTask'))).toBe(false);
		await fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Dispatch' }));
		await act(() => new Promise((r) => setTimeout(r, 0)));
		const starts = bodies.filter((b) => b.query.includes('startTask'));
		expect(starts.map((b) => b.variables)).toEqual([{ id: '1', key: 'k' }]);
		expect(load).not.toHaveBeenCalled();
	});

	it.each([
		['/list/vigie', 'vigie/List', 'vigie'],
		['/list', 'All projects / List', null]
	])("shows %s's task list through the web API", async (pathname, heading, project) => {
		const load = vi.fn(async () => EMPTY);
		const bodies: { query: string; variables: Record<string, unknown> }[] = [];
		const fetchFn: Fetch = async (_input, init) => {
			bodies.push(JSON.parse(init.body as string));
			const data = { board: board([summary({ title: 'Plan it' })], [], project), projectList: [projectEntry('vigie')] };
			return new Response(JSON.stringify({ data }), { status: 200 });
		};
		render(App, { loadLimits, loadProjects, pathname, load, now: () => 0, fetchFn, loadChatProjects });
		await act(() => new Promise((r) => setTimeout(r, 0)));
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe(heading);
		const nav = screen.getByRole('navigation', { name: 'Gordon' });
		expect(within(nav).getByRole('link', { name: 'Board' }).getAttribute('aria-current')).toBe('page');
		const views = screen.getByRole('navigation', { name: 'Views' });
		expect(within(views).getByRole('link', { name: 'List' }).getAttribute('aria-current')).toBe('page');
		expect(screen.getByRole('table').querySelector('tbody a')?.textContent).toBe('Plan it');
		expect(bodies.map((b) => b.variables)).toEqual([{ project }]);
		expect(load).not.toHaveBeenCalled();
	});

	it.each([
		['/board/wiki', 'wiki'],
		['/list/wiki', 'wiki'],
		['/', null]
	])('lists every project in the navigation on %s, its board current there', async (pathname, current) => {
		const projects = vi.fn(async () => [projectEntry('gordon'), projectEntry('wiki')]);
		const fetchFn: Fetch = async () =>
			new Response(JSON.stringify({ data: { board: board([], [], current), projectList: [] } }), { status: 200 });
		render(App, { loadLimits, loadProjects: projects, pathname, load: vi.fn(async () => EMPTY), now: () => 0, fetchFn, loadChatProjects });
		await act(() => new Promise((r) => setTimeout(r, 0)));
		const nav = screen.getByRole('navigation', { name: 'Gordon' });
		const list = within(nav).getByRole('region', { name: 'Projects' });
		expect(within(list).getAllByRole('link').map((a) => [a.textContent, a.getAttribute('aria-current')])).toEqual([
			['gordon', null],
			['wiki', current === 'wiki' ? 'page' : null]
		]);
		expect(projects).toHaveBeenCalledTimes(1);
	});

	it.each([
		['/board/wiki', true],
		['/board', true],
		['/list/wiki', false],
		['/', false]
	])('fits the shell to the window on %s: %s', async (pathname, fit) => {
		const fetchFn: Fetch = async () =>
			new Response(JSON.stringify({ data: { board: board([], [], null), projectList: [] } }), { status: 200 });
		render(App, { loadLimits, loadProjects, pathname, load: vi.fn(async () => EMPTY), now: () => 0, fetchFn });
		await act(() => new Promise((r) => setTimeout(r, 0)));
		const shell = screen.getByRole('navigation', { name: 'Gordon' }).parentElement;
		expect(shell?.classList.contains('shell')).toBe(true);
		expect(shell?.classList.contains('fit')).toBe(fit);
	});

	it("shows a parent's page through the web API at /tasks/{id}/graph", async () => {
		const load = vi.fn(async () => EMPTY);
		const bodies: { query: string; variables: Record<string, unknown> }[] = [];
		const fetchFn: Fetch = async (_input, init) => {
			bodies.push(JSON.parse(init.body as string));
			const data = { taskGraph: { task: summary({ id: '5', title: 'Epic' }), subtasks: [], edges: [], lastMessages: [] } };
			return new Response(JSON.stringify({ data }), { status: 200 });
		};
		render(App, { loadLimits, loadProjects, pathname: '/tasks/5/graph', load, now: () => 0, fetchFn, loadChatProjects });
		await act(() => new Promise((r) => setTimeout(r, 0)));
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('gordon/Subtasks');
		expect(screen.getByRole('main').parentElement?.classList.contains('project-colored')).toBe(false);
		expect(screen.getByRole('heading', { level: 2 }).textContent).toBe('#5 Epic');
		expect(bodies.map((b) => b.variables)).toEqual([{ id: '5' }]);
		expect(load).not.toHaveBeenCalled();
	});

	it.each([
		['/tasks/5/history', 'History', 'query Task('],
		['/tasks/5/cost', 'Cost', 'query TaskCost(']
	])('shows %s through the web API', async (pathname, heading, query) => {
		const load = vi.fn(async () => EMPTY);
		const bodies: { query: string; variables: Record<string, unknown> }[] = [];
		const fetchFn: Fetch = async (_input, init) => {
			bodies.push(JSON.parse(init.body as string));
			return new Response(JSON.stringify({ data: { task: null } }), { status: 200 });
		};
		render(App, { loadLimits, loadProjects, pathname, load, now: () => 0, fetchFn, loadChatProjects });
		await act(() => new Promise((r) => setTimeout(r, 0)));
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe(heading);
		expect(screen.getByText('No task has this id.')).toBeTruthy();
		expect(bodies.map((b) => [b.query.slice(0, query.length), b.variables])).toEqual([[query, { id: '5' }]]);
		expect(load).not.toHaveBeenCalled();
	});

	it('says no page has an old Vikunja link address', () => {
		render(App, { loadLimits, loadProjects, pathname: '/vikunja/tasks/42', load: vi.fn(async () => EMPTY), now: () => 0 });
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('Not found');
		expect(screen.getByRole('main').textContent).toContain('No page has this address.');
	});

	it('says no page has an unknown address', () => {
		render(App, { loadLimits, loadProjects, pathname: '/nowhere', load: vi.fn(async () => EMPTY), now: () => 0 });
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('Not found');
		expect(screen.getByRole('main').textContent).toContain('No page has this address.');
	});
});
