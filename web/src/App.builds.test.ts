import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import App from './App.svelte';
import type { Fetch } from './lib/api';
import { BUILD_OUTPUT_QUERY } from './lib/buildoutput';
import { CANCEL_BUILD_MUTATION, type BuildsStatus } from './lib/builds';
import { RUN_EVENTS_QUERY } from './lib/thread';
import { runMessage, stream } from './lib/thread.fixture';
import { build, builds, cancelResult, queue, snapshot } from './lib/builds.fixture';
import type { BuildsStreamHandlers } from './lib/buildsstream';

const EMPTY = { waitingOnYou: [], readyToMerge: [], review: [], accounts: [] };
const loadLimits = async () => ({ accounts: [], github: [] });
const load = async () => EMPTY;
const settle = () => act(() => new Promise((r) => setTimeout(r, 0)));

describe('App builds', () => {
	it.each<[BuildsStatus, boolean]>([
		['OFF', false],
		['CONNECTING', true],
		['UP', true],
		['DOWN', true]
	])('with the builds %s shows their link: %s', async (status, shown) => {
		render(App, { loadLimits, load, pathname: '/', now: () => 0, loadBuildsStatus: async () => status });
		await settle();
		const link = screen.queryByRole('link', { name: 'Builds' });
		expect(link?.getAttribute('href')).toBe(shown ? '/builds' : undefined);
	});

	it('hides the link when the status cannot be read', async () => {
		const loadBuildsStatus = vi.fn(async (): Promise<BuildsStatus> => {
			throw new Error('database unavailable');
		});
		render(App, { loadLimits, load, pathname: '/', now: () => 0, loadBuildsStatus });
		await settle();
		expect(loadBuildsStatus).toHaveBeenCalledTimes(1);
		expect(screen.queryByRole('link', { name: 'Builds' })).toBeNull();
	});

	it.each(['/builds', '/builds/'])('shows the builds page at %s and cancels through the web API', async (pathname) => {
		let handlers: BuildsStreamHandlers | undefined;
		const subscribeBuilds = vi.fn((h: BuildsStreamHandlers) => {
			handlers = h;
			return () => {};
		});
		const bodies: { query: string; variables: Record<string, unknown> }[] = [];
		const fetchFn: Fetch = async (_input, init) => {
			bodies.push(JSON.parse(init.body as string));
			return new Response(JSON.stringify({ data: { cancelBuild: cancelResult() } }), { status: 200 });
		};
		const inbox = vi.fn(load);
		render(App, {
			loadLimits,
			load: inbox,
			pathname,
			now: () => Date.parse('2026-12-09T12:00:00Z'),
			fetchFn,
			subscribeBuilds,
			loadBuildsStatus: async () => 'UP'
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
		expect(bodies).toEqual([{ query: CANCEL_BUILD_MUTATION, variables: { id: 'b-9' } }]);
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
			subscribeBuilds,
			loadBuildsStatus: async () => 'UP'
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
			loadBuildsStatus: async () => 'UP'
		});
		await settle();
		await act(() => {
			handlers!.onconnection({ state: 'open' });
			handlers!.onbuilds(builds({ snapshot: snapshot({ queues: [queue({ running: build({ id: 'b-9' }), pending: [build({ id: 'b-10', state: 'queued' })] })] }) }));
		});
		expect([...container.querySelectorAll('li.build.linked')].map((li) => li.getAttribute('data-id'))).toEqual(['b-9']);
	});
});
