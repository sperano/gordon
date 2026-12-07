import { act, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import App from './App.svelte';
import type { Fetch } from './lib/api';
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

	it('says no page has an unknown address', () => {
		render(App, { pathname: '/nowhere', load: vi.fn(async () => EMPTY), now: () => 0 });
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('Not found');
		expect(screen.getByRole('main').textContent).toContain('No page has this address.');
	});
});
