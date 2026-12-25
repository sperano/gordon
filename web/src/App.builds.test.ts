import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import App from './App.svelte';
import type { Fetch } from './lib/api';
import { BUILD_OUTPUT_QUERY } from './lib/buildoutput';
import { CANCEL_BUILD_MUTATION, CANCEL_OUTCOME_QUERY } from './lib/builds';
import { CREATE_POLL_MS } from './lib/newtaskoutcome';
import { RUN_EVENTS_QUERY } from './lib/thread';
import { runMessage, stream } from './lib/thread.fixture';
import { build, builds, queue, snapshot } from './lib/builds.fixture';
import type { BuildsStreamHandlers } from './lib/buildsstream';

/** No project has a chat, so the shell sends no chat read through fetchFn. */
const loadChatProjects = async (): Promise<string[]> => [];

const EMPTY = { waitingOnYou: [], awaitingApproval: [], readyToMerge: [], review: [], unreadChats: [], accounts: [] };
const loadLimits = async () => ({ accounts: [], github: [] });
const load = async () => EMPTY;
const KEY = '00000000-0000-4000-8000-000000000001';
const settle = () => act(() => new Promise((r) => setTimeout(r, 0)));

describe('App builds', () => {
	afterEach(() => {
		vi.useRealTimers();
		vi.restoreAllMocks();
	});

	it('shows the link once the builds are read', async () => {
		render(App, { loadLimits, load, pathname: '/', now: () => 0, loadBuildsAvailable: async () => true });
		await settle();
		expect(screen.getByRole('link', { name: 'Builds' }).getAttribute('href')).toBe('/builds');
	});

	it('hides the link when the builds cannot be read', async () => {
		const loadBuildsAvailable = vi.fn(async (): Promise<boolean> => {
			throw new Error('database unavailable');
		});
		render(App, { loadLimits, load, pathname: '/', now: () => 0, loadBuildsAvailable });
		await settle();
		expect(loadBuildsAvailable).toHaveBeenCalledTimes(1);
		expect(screen.queryByRole('link', { name: 'Builds' })).toBeNull();
	});

	it.each(['/builds', '/builds/'])('shows the builds page at %s and cancels through the web API with a key and polls its outcome', async (pathname) => {
		let handlers: BuildsStreamHandlers | undefined;
		const subscribeBuilds = vi.fn((h: BuildsStreamHandlers) => {
			handlers = h;
			return () => {};
		});
		vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval', 'Date'] });
		vi.spyOn(crypto, 'randomUUID').mockReturnValue('00000000-0000-4000-8000-000000000001');
		const bodies: { query: string; variables: Record<string, unknown> }[] = [];
		const fetchFn: Fetch = async (_input, init) => {
			const body = JSON.parse(init.body as string);
			bodies.push(body);
			const data =
				body.query === CANCEL_BUILD_MUTATION
					? { cancelBuild: { build: 'b-9', duplicate: false } }
					: { cancelBuildOutcome: { state: 'RECORDED', unchanged: false, reason: null } };
			return new Response(JSON.stringify({ data }), { status: 200 });
		};
		const inbox = vi.fn(load);
		render(App, {
			loadLimits,
			load: inbox,
			pathname,
			now: () => Date.parse('2026-12-09T12:00:00Z'),
			fetchFn,
			loadChatProjects,
			subscribeBuilds,
			loadBuildsAvailable: async () => true
		});
		await settle();
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('Builds');
		expect(screen.getByRole('link', { name: 'Builds' }).getAttribute('aria-current')).toBe('page');
		expect(subscribeBuilds).toHaveBeenCalledTimes(1);
		expect(inbox).not.toHaveBeenCalled();
		await act(() => {
			handlers!.onconnection({ state: 'open' });
			handlers!.onbuilds(builds({ snapshot: snapshot({ queues: [queue({ running: build({ id: 'b-9' }) })] }) }));
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel build b-9' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Confirm' }));
		await settle();
		expect(bodies).toEqual([{ query: CANCEL_BUILD_MUTATION, variables: { id: 'b-9', key: KEY } }]);
		expect(screen.getByText('Cancelling…')).toBeTruthy();
		await act(() => vi.advanceTimersByTimeAsync(CREATE_POLL_MS));
		await settle();
		expect(bodies.slice(1)).toEqual([{ query: CANCEL_OUTCOME_QUERY, variables: { key: KEY } }]);
		expect(screen.getByText('Build b-9 cancelled.')).toBeTruthy();
	});

	it("reads a build's output through the web API", async () => {
		let handlers: BuildsStreamHandlers | undefined;
		const subscribeBuilds = vi.fn((h: BuildsStreamHandlers) => {
			handlers = h;
			return () => {};
		});
		const bodies: { query: string; variables: Record<string, unknown> }[] = [];
		const fetchFn: Fetch = async (_input, init) => {
			const body = JSON.parse(init.body as string);
			bodies.push(body);
			const data =
				body.query === BUILD_OUTPUT_QUERY
					? { buildOutput: stream('aa', { events: 1, ended: 'run_finished' }) }
					: { runEvents: { events: [{ pos: '1', event: JSON.stringify(runMessage(1, 'pushed the image')) }], next: null } };
			return new Response(JSON.stringify({ data }), { status: 200 });
		};
		render(App, {
			loadLimits,
			load,
			pathname: '/builds',
			now: () => Date.parse('2026-12-09T12:00:00Z'),
			fetchFn,
			loadChatProjects,
			subscribeBuilds,
			loadBuildsAvailable: async () => true
		});
		await settle();
		await act(() => {
			handlers!.onconnection({ state: 'open' });
			handlers!.onbuilds(
				builds({ snapshot: snapshot({ queues: [queue({ running: build({ id: 'b-9', taskName: 'img-puckdb-b-9' }) })] }) })
			);
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Output' }));
		await settle();
		await settle();
		expect(bodies).toEqual([
			{ query: BUILD_OUTPUT_QUERY, variables: { name: 'img-puckdb-b-9' } },
			{ query: RUN_EVENTS_QUERY, variables: { uid: 'aa', after: null } }
		]);
		expect(screen.getByText('pushed the image')).toBeTruthy();
	});

	it('passes the build its hash names to the builds page', async () => {
		let handlers: BuildsStreamHandlers | undefined;
		const subscribeBuilds = vi.fn((h: BuildsStreamHandlers) => {
			handlers = h;
			return () => {};
		});
		const { container } = render(App, {
			loadLimits,
			load,
			pathname: '/builds',
			hash: '#build-b-9',
			now: () => Date.parse('2026-12-09T12:00:00Z'),
			subscribeBuilds,
			loadBuildsAvailable: async () => true
		});
		await settle();
		await act(() => {
			handlers!.onconnection({ state: 'open' });
			handlers!.onbuilds(builds({ snapshot: snapshot({ queues: [queue({ running: build({ id: 'b-9' }), pending: [build({ id: 'b-10', state: 'queued' })] })] }) }));
		});
		expect([...container.querySelectorAll('li.build.linked')].map((li) => li.getAttribute('data-id'))).toEqual(['b-9']);
	});

	it('marks the build whose id link was clicked on the builds page', async () => {
		let handlers: BuildsStreamHandlers | undefined;
		const subscribeBuilds = vi.fn((h: BuildsStreamHandlers) => {
			handlers = h;
			return () => {};
		});
		window.history.replaceState(null, '', '/builds');
		const { container } = render(App, {
			loadLimits,
			load,
			pathname: '/builds',
			hash: '',
			now: () => Date.parse('2026-12-09T12:00:00Z'),
			subscribeBuilds,
			loadBuildsAvailable: async () => true
		});
		await settle();
		await act(() => {
			handlers!.onconnection({ state: 'open' });
			handlers!.onbuilds(builds({ snapshot: snapshot({ queues: [queue({ running: build({ id: 'b-9' }), pending: [build({ id: 'b-10', state: 'queued' })] })] }) }));
		});
		const linked = () => [...container.querySelectorAll('li.build.linked')].map((li) => li.getAttribute('data-id'));
		expect(linked()).toEqual([]);
		try {
			const changed = new Promise((r) => window.addEventListener('hashchange', r, { once: true }));
			await fireEvent.click(screen.getByRole('link', { name: 'b-10' }));
			await act(() => changed);
			expect(window.location.hash).toBe('#build-b-10');
			expect(linked()).toEqual(['b-10']);
		} finally {
			window.history.replaceState(null, '', '/');
		}
	});
});
