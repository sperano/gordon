import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, onTestFinished, vi } from 'vitest';
import BuildsPage from './BuildsPage.svelte';
import type { OutputReaders } from './buildoutput';
import { BUILDS_VIEW_STORAGE_KEY } from './buildslist';
import type { Builds } from './builds';
import type { Watched } from './newtaskoutcome';
import { build, builds, queue, snapshot } from './builds.fixture';
import type { BuildsStreamHandlers, Connection } from './buildsstream';

const NOW = Date.parse('2026-12-09T12:00:00Z');

const RUNNING = build({ id: 'run-1', taskName: 'image-build-puckdb-run-1', node: 'rpi-3' });
const PENDING = build({
	id: 'pend-1',
	state: 'queued',
	startedAt: null,
	createdAt: '2026-12-09T11:58:00Z'
});
const SUCCEEDED = build({
	id: 'done-1',
	image: 'vigie',
	state: 'succeeded',
	startedAt: '2026-12-09T09:00:00Z',
	finishedAt: '2026-12-09T09:09:00Z',
	taskName: 'image-build-vigie-done-1',
	node: 'rpi-4',
	result: '{"status":"published","pinPullRequest":"https://github.com/sperano/hollingsworth/pull/900"}'
});
const FAILED = build({
	id: 'done-2',
	state: 'failed',
	sha: null,
	startedAt: null,
	finishedAt: '2026-12-09T08:00:00Z',
	result: '{"step":"push","error":"denied"}'
});
const QUEUES = [queue({ image: 'vigie', finished: [SUCCEEDED] }), queue({ running: RUNNING, pending: [PENDING], finished: [FAILED] })];
const PAGE = builds({ snapshot: snapshot({ queues: QUEUES }) });

function memory(items: Record<string, string> = {}): Storage {
	return {
		getItem: (k: string) => items[k] ?? null,
		setItem: (k: string, v: string) => void (items[k] = v),
		removeItem: (k: string) => void delete items[k],
		clear: () => undefined,
		key: () => null,
		length: 0
	} as Storage;
}

function noOutput(): OutputReaders {
	return {
		stream: vi.fn(async () => null),
		events: vi.fn(async () => ({ events: [], next: null }))
	};
}

interface Options {
	cancel?: (id: string) => Promise<Watched>;
	output?: OutputReaders;
	linked?: string;
	items?: Record<string, string>;
}

/** The page in its list view (stored), showing value. */
async function show(value: Builds, opts: Options = {}) {
	let handlers: BuildsStreamHandlers | undefined;
	const subscribe = (h: BuildsStreamHandlers) => {
		handlers = h;
		return () => {};
	};
	const items = opts.items ?? { [BUILDS_VIEW_STORAGE_KEY]: 'list' };
	const cancel = vi.fn(opts.cancel ?? (async (): Promise<Watched> => ({ state: 'recorded' })));
	const output = opts.output ?? noOutput();
	const view = render(BuildsPage, {
		subscribe,
		cancel,
		output,
		now: () => NOW,
		linked: opts.linked,
		store: memory(items)
	});
	await act(() => handlers!.onconnection({ state: 'open' }));
	await act(() => handlers!.onbuilds(value));
	const send = (b: Builds) => act(() => handlers!.onbuilds(b));
	const connect = (c: Connection) => act(() => handlers!.onconnection(c));
	return { view, items, cancel, output, send, connect };
}

const text = (el: Element) => el.textContent?.replace(/\s+/g, ' ').trim();
const table = () => within(screen.getByRole('region', { name: 'Builds' })).getByRole('table');
/** Each body row's cells, their texts joined by a space. */
const bodyRows = () =>
	within(table())
		.getAllByRole('row')
		.slice(1)
		.map((tr) => [...(tr as HTMLTableRowElement).cells].map(text).filter((t) => t !== '').join(' '));
const viewButton = (name: string) =>
	within(screen.getByRole('group', { name: 'View' })).getByRole('button', {
		name
	});

describe('BuildsPage list view', () => {
	it('starts on the queues, and switches to the list and back, keeping the choice', async () => {
		const { items } = await show(PAGE, { items: {} });
		expect(viewButton('Queues').getAttribute('aria-pressed')).toBe('true');
		expect(viewButton('List').getAttribute('aria-pressed')).toBe('false');
		expect(screen.getByRole('region', { name: 'puckdb hollingsworth' })).toBeTruthy();
		expect(screen.queryByRole('table')).toBeNull();

		await fireEvent.click(viewButton('List'));
		expect(viewButton('List').getAttribute('aria-pressed')).toBe('true');
		expect(items).toEqual({ [BUILDS_VIEW_STORAGE_KEY]: 'list' });
		expect(screen.queryByRole('region', { name: 'puckdb hollingsworth' })).toBeNull();
		expect(table()).toBeTruthy();

		await fireEvent.click(viewButton('Queues'));
		expect(items).toEqual({ [BUILDS_VIEW_STORAGE_KEY]: 'queues' });
		expect(screen.queryByRole('table')).toBeNull();
		expect(screen.getByRole('region', { name: 'puckdb hollingsworth' })).toBeTruthy();
	});

	it('lists every build of every queue in one table, active first, then the recent ones newest first', async () => {
		await show(PAGE);
		expect(within(table()).getAllByRole('columnheader').map(text)).toEqual([
			'State',
			'ID',
			'Image',
			'Environment',
			'Node',
			'Commit',
			'When',
			'Details',
			'Actions'
		]);
		expect(bodyRows()).toEqual([
			'running run-1 puckdb hollingsworth rpi-3 0123456 started 5m ago api · eric Output Cancel',
			'queued pend-1 puckdb hollingsworth 0123456 queued 2m ago api · eric Cancel',
			'succeeded done-1 vigie hollingsworth rpi-4 0123456 finished 2h ago api · eric · took 9m pin PR Output',
			'failed done-2 puckdb hollingsworth finished 4h ago api · eric push: denied'
		]);
		const pin = within(table()).getByRole('link', { name: 'pin PR' });
		expect(pin.getAttribute('href')).toBe('https://github.com/sperano/hollingsworth/pull/900');
		const id = within(table()).getByRole('link', { name: 'done-2' });
		expect(id.getAttribute('href')).toBe('/builds#build-done-2');
		expect(id.getAttribute('title')).toBe('Link to build done-2');
		expect(within(table()).getAllByText('0123456')[0].getAttribute('title')).toBe(RUNNING.sha);
	});

	it("names a TestFlight upload and its build number in the upload's details", async () => {
		const uploaded = build({
			id: 'tf-0',
			image: 'gordon-swift',
			artifact: 'testflight',
			state: 'succeeded',
			startedAt: '2026-12-09T09:00:00Z',
			finishedAt: '2026-12-09T09:09:00Z',
			result: '{"status":"succeeded","testflightBuild":10003}'
		});
		await show(builds({ snapshot: snapshot({ queues: [queue({ image: 'gordon-swift', finished: [uploaded] })] }) }));
		expect(bodyRows()).toEqual([
			'succeeded tf-0 gordon-swift hollingsworth 0123456 finished 2h ago TestFlight build 10003 · api · eric · took 9m'
		]);
	});

	it('says when no build is listed', async () => {
		await show(builds({ snapshot: snapshot({ queues: [queue()] }) }));
		expect(screen.getByText('No build is queued, running or recent.')).toBeTruthy();
		expect(screen.queryByRole('table')).toBeNull();
	});

	it('updates from the subscription', async () => {
		const { send } = await show(PAGE);
		await send(
			builds({
				snapshot: snapshot({
					queues: [
						queue({
							running: {
								...PENDING,
								state: 'running',
								startedAt: '2026-12-09T11:59:30Z'
							}
						})
					]
				})
			})
		);
		expect(bodyRows()).toEqual(['running pend-1 puckdb hollingsworth 0123456 started just now api · eric Cancel']);
	});

	it('cancels a build from the list after the confirmation and shows the answer above it', async () => {
		const { cancel } = await show(PAGE);
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel build pend-1' }));
		expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Confirm' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Confirm' }));
		await act(() => Promise.resolve());
		expect(cancel.mock.calls).toEqual([['pend-1']]);
		const notice = within(screen.getByRole('region', { name: 'Builds' })).getByText('Build pend-1 cancelled.');
		expect(notice.className).toContain('success');
		await fireEvent.click(within(notice).getByRole('button', { name: 'Dismiss' }));
		expect(screen.queryByText('Build pend-1 cancelled.')).toBeNull();
	});

	it('says the cancel is on its way until Gordon says what became of it', async () => {
		let answer!: (r: Watched) => void;
		await show(PAGE, { cancel: () => new Promise<Watched>((r) => (answer = r)) });
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel build pend-1' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Confirm' }));
		expect(screen.getByText('Cancelling…')).toBeTruthy();
		expect(screen.queryByRole('button', { name: 'Cancel build pend-1' })).toBeNull();
		await act(() => answer({ state: 'recorded' }));
		expect(screen.queryByText('Cancelling…')).toBeNull();
		expect(screen.getByText('Build pend-1 cancelled.')).toBeTruthy();
	});

	it("shows a list cancel's answer on its queue's card only after a switch of view, and back in the list", async () => {
		await show(PAGE, {
			cancel: async () => {
				throw new Error('Gordon unavailable');
			}
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel build run-1' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Confirm' }));
		await act(() => Promise.resolve());
		await fireEvent.click(viewButton('Queues'));
		const message = 'Could not cancel build run-1: Gordon unavailable';
		expect(within(screen.getByRole('region', { name: 'puckdb hollingsworth' })).getByText(message).className).toContain('danger');
		expect(within(screen.getByRole('region', { name: 'vigie hollingsworth' })).queryByText(message)).toBeNull();
		await fireEvent.click(viewButton('List'));
		expect(screen.getByText(message).className).toContain('danger');
	});

	it('keeps a cancel sent from a queue in flight in the list, and shows its answer there', async () => {
		let answer!: (r: Watched) => void;
		const { cancel } = await show(PAGE, {
			items: {},
			cancel: () => new Promise<Watched>((r) => (answer = r))
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel build pend-1' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Confirm' }));
		await fireEvent.click(viewButton('List'));
		expect(screen.getByText('Cancelling…')).toBeTruthy();
		expect(screen.queryByRole('button', { name: 'Cancel build pend-1' })).toBeNull();
		await act(() => answer({ state: 'recorded' }));
		expect(cancel.mock.calls).toEqual([['pend-1']]);
		expect(within(screen.getByRole('region', { name: 'Builds' })).getByText('Build pend-1 cancelled.')).toBeTruthy();
		await fireEvent.click(viewButton('Queues'));
		expect(within(screen.getByRole('region', { name: 'puckdb hollingsworth' })).getByText('Build pend-1 cancelled.')).toBeTruthy();
	});

	it("shows a build's reason under its details, but not a failed one's twice", async () => {
		const waiting = build({ id: 'pend-2', state: 'queued', startedAt: null, reason: 'waiting for a builder' });
		const failed = build({
			id: 'done-3',
			state: 'failed',
			startedAt: null,
			finishedAt: '2026-12-09T08:00:00Z',
			reason: 'builder lost',
			result: null
		});
		const { view } = await show(builds({ snapshot: snapshot({ queues: [queue({ pending: [waiting], finished: [failed] })] }) }));
		const details = (id: string) => view.container.querySelector(`tr[data-id="${id}"] td.details`)!;
		expect([...details('pend-2').querySelectorAll('.note')].map(text)).toEqual(['waiting for a builder']);
		expect(details('done-3').querySelectorAll('.note')).toHaveLength(0);
		expect([...details('done-3').querySelectorAll('.failure')].map(text)).toEqual(['builder lost']);
	});

	it('offers no cancel on a stale snapshot', async () => {
		const { connect } = await show(builds({ snapshot: snapshot({ queues: QUEUES }) }));
		await connect({ state: 'retrying', error: 'Gordon is unreachable', retryInMs: 2000 });
		expect(bodyRows()).toHaveLength(4);
		expect(screen.queryAllByRole('button', { name: /^Cancel build/ })).toEqual([]);
	});

	it("opens and hides a build's output in a row under it", async () => {
		const { output } = await show(PAGE);
		const toggle = screen.getAllByRole('button', { name: 'Output' })[1];
		expect(toggle.getAttribute('aria-expanded')).toBe('false');
		await fireEvent.click(toggle);
		await act(() => new Promise((r) => setTimeout(r, 0)));
		expect(output.stream).toHaveBeenCalledWith('image-build-vigie-done-1');
		const panel = screen.getByLabelText('Output of image-build-vigie-done-1');
		const row = panel.closest('tr')!;
		expect(row.previousElementSibling?.getAttribute('data-id')).toBe('done-1');
		expect(row.querySelector('td')?.getAttribute('colspan')).toBe('9');
		await fireEvent.click(screen.getByRole('button', { name: 'Hide output' }));
		expect(screen.queryByLabelText('Output of image-build-vigie-done-1')).toBeNull();
	});

	it('marks the build a link names, scrolls to it and shows its output', async () => {
		const scroll = vi.spyOn(Element.prototype, 'scrollIntoView');
		onTestFinished(() => scroll.mockRestore());
		const { output, view } = await show(PAGE, { linked: 'done-1' });
		const marked = view.container.querySelectorAll('tr.linked');
		expect([...marked].map((tr) => tr.getAttribute('data-id'))).toEqual(['done-1']);
		expect(scroll.mock.contexts).toEqual([marked[0]]);
		expect(output.stream).toHaveBeenCalledTimes(1);
		expect(output.stream).toHaveBeenCalledWith('image-build-vigie-done-1');
	});
});
