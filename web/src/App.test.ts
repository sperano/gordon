import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import App from './App.svelte';
import type { Fetch } from './lib/api';
import { board, summary } from './lib/board.fixture';
import { FakeSource } from './lib/taskstream.fake';
import { entry, thread } from './lib/thread.fixture';

const EMPTY = { waitingOnYou: [], review: [] };

describe('App', () => {
	it('renders the shell with the theme switch and the inbox at /', async () => {
		const load = vi.fn(async () => EMPTY);
		render(App, { pathname: '/', load, now: () => 0 });
		await act(() => Promise.resolve());
		const nav = screen.getByRole('navigation', { name: 'Gordon' });
		expect(nav.textContent).toContain('one app, one ledger');
		expect(nav.querySelector('fieldset legend')?.textContent).toBe('Theme');
		const inboxLink = screen.getByRole('link', { name: 'Inbox' });
		expect(inboxLink.getAttribute('href')).toBe('/');
		expect(inboxLink.getAttribute('aria-current')).toBe('page');
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('Inbox');
		expect(load).toHaveBeenCalledTimes(1);
		expect(screen.getByRole('region', { name: 'Waiting on you' })).toBeTruthy();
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
			pathname: '/tasks/132',
			load,
			now: () => 0,
			fetchFn,
			openSource: (url: string) => {
				const s = new FakeSource(url);
				sources.push(s);
				return s;
			}
		});
		await act(() => new Promise((r) => setTimeout(r, 0)));
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('Task');
		expect(screen.getByRole('heading', { level: 2 }).textContent).toBe('Add retry');
		expect(bodies.map((b) => b.variables)).toEqual([{ id: '132' }]);
		expect(sources.map((s) => s.url)).toEqual(['/api/tasks/132/events?after=7']);
		expect(screen.getByRole('link', { name: 'Inbox' }).getAttribute('aria-current')).toBeNull();
		expect(load).not.toHaveBeenCalled();
	});

	it.each([
		['/board/vigie', 'vigie / Board', 'vigie'],
		['/board', 'All projects / Board', null]
	])("shows %s's board through the web API and sends a drop's command", async (pathname, heading, project) => {
		const load = vi.fn(async () => EMPTY);
		const bodies: { query: string; variables: Record<string, unknown> }[] = [];
		const fetchFn: Fetch = async (_input, init) => {
			const body = JSON.parse(init.body as string);
			bodies.push(body);
			const data = body.query.startsWith('mutation')
				? { startTask: { task: '1', command: 'start', duplicate: false } }
				: { board: board([summary({ title: 'Plan it' })], [], project), projects: ['vigie'] };
			return new Response(JSON.stringify({ data }), { status: 200 });
		};
		render(App, { pathname, load, now: () => 0, fetchFn, newKey: () => 'k' });
		await act(() => new Promise((r) => setTimeout(r, 0)));
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe(heading);
		expect(screen.getByRole('link', { name: 'Board' }).getAttribute('aria-current')).toBe('page');
		expect(screen.getByRole('link', { name: 'Inbox' }).getAttribute('aria-current')).toBeNull();
		await fireEvent.dragStart(screen.getByRole('link', { name: 'Plan it' }).closest('li')!);
		await fireEvent.drop(screen.getByRole('region', { name: 'running' }));
		await act(() => new Promise((r) => setTimeout(r, 0)));
		expect(bodies.map((b) => b.variables)).toEqual([{ project }, { id: '1', key: 'k' }, { project }]);
		expect(load).not.toHaveBeenCalled();
	});

	it("shows a parent's page through the web API at /tasks/{id}/graph", async () => {
		const load = vi.fn(async () => EMPTY);
		const bodies: { query: string; variables: Record<string, unknown> }[] = [];
		const fetchFn: Fetch = async (_input, init) => {
			bodies.push(JSON.parse(init.body as string));
			const data = { taskGraph: { task: summary({ id: '5', title: 'Epic' }), subtasks: [], edges: [], lastMessages: [] } };
			return new Response(JSON.stringify({ data }), { status: 200 });
		};
		render(App, { pathname: '/tasks/5/graph', load, now: () => 0, fetchFn });
		await act(() => new Promise((r) => setTimeout(r, 0)));
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('Subtasks');
		expect(screen.getByRole('heading', { level: 2 }).textContent).toBe('#101 Epic');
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
		render(App, { pathname, load, now: () => 0, fetchFn });
		await act(() => new Promise((r) => setTimeout(r, 0)));
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe(heading);
		expect(screen.getByText('No task has this id.')).toBeTruthy();
		expect(bodies.map((b) => [b.query.slice(0, query.length), b.variables])).toEqual([[query, { id: '5' }]]);
		expect(load).not.toHaveBeenCalled();
	});

	it('replaces an old Vikunja link with the Gordon task page', async () => {
		const bodies: { query: string; variables: Record<string, unknown> }[] = [];
		const fetchFn: Fetch = async (_input, init) => {
			const body = JSON.parse(init.body as string);
			bodies.push(body);
			const data = body.query.includes('taskByVikunjaId') ? { taskByVikunjaId: { id: '9' } } : { task: null };
			return new Response(JSON.stringify({ data }), { status: 200 });
		};
		const replaceState = vi.spyOn(window.history, 'replaceState');
		render(App, { pathname: '/vikunja/tasks/42', load: vi.fn(async () => EMPTY), now: () => 0, fetchFn });
		await act(() => new Promise((r) => setTimeout(r, 0)));
		expect(bodies[0].variables).toEqual({ vikunjaId: 42 });
		expect(replaceState).toHaveBeenCalledWith(null, '', '/tasks/9');
		expect(bodies[1].variables).toEqual({ id: '9' });
		replaceState.mockRestore();
	});

	it('says when an old Vikunja link has no Gordon task', async () => {
		const fetchFn: Fetch = async () => new Response(JSON.stringify({ data: { taskByVikunjaId: null } }), { status: 200 });
		render(App, { pathname: '/vikunja/tasks/42', load: vi.fn(async () => EMPTY), now: () => 0, fetchFn });
		await act(() => new Promise((r) => setTimeout(r, 0)));
		expect(screen.getByText(/No Gordon task for Vikunja task 42/)).toBeTruthy();
	});

	it('says no page has an unknown address', () => {
		render(App, { pathname: '/nowhere', load: vi.fn(async () => EMPTY), now: () => 0 });
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('Not found');
		expect(screen.getByRole('main').textContent).toContain('No page has this address.');
	});
});
