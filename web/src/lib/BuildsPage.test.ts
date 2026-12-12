import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, onTestFinished, vi } from 'vitest';
import BuildsPage from './BuildsPage.svelte';
import type { OutputReaders } from './buildoutput';
import type { Builds, CancelResult } from './builds';
import { build, builder, builds, cancelResult, queue, snapshot } from './builds.fixture';
import type { BuildsStreamHandlers, Connection } from './buildsstream';

const NOW = Date.parse('2026-12-09T12:00:00Z');

const RUNNING = build({ id: 'run-1', taskName: 'image-build-puckdb-run-1' });
const QUEUED = build({
	id: 'pend-1',
	state: 'queued',
	kind: 'branch-head',
	source: 'push',
	requestedBy: 'github:eric',
	sha: '89abcdef0123456789abcdef0123456789abcdef',
	startedAt: null,
	createdAt: '2026-12-09T11:58:00Z'
});
const WAITING = build({
	id: 'pend-2',
	state: 'waiting',
	reason: 'quiet window until 2026-12-09T12:05:00Z',
	attempt: 2,
	startedAt: null,
	notBefore: '2026-12-09T12:05:00Z',
	mergedIds: ['a', 'b']
});
const SUCCEEDED = build({
	id: 'done-1',
	state: 'succeeded',
	startedAt: '2026-12-09T09:00:00Z',
	finishedAt: '2026-12-09T09:09:00Z',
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
const BUSY = queue({ running: RUNNING, pending: [QUEUED, WAITING], finished: [SUCCEEDED, FAILED] });
const IDLE = queue({ image: 'vigie', finished: [SUCCEEDED] });
const EMPTY = queue({ image: 'sillage' });

/** A subscription the test drives. */
function subscription() {
	let handlers: BuildsStreamHandlers | undefined;
	const stop = vi.fn();
	const subscribe = vi.fn((h: BuildsStreamHandlers) => {
		handlers = h;
		return stop;
	});
	const send = (b: Builds) => act(() => handlers!.onbuilds(b));
	const connect = (c: Connection) => act(() => handlers!.onconnection(c));
	return { subscribe, stop, send, connect };
}

function canceller(answer: CancelResult | Error = cancelResult()) {
	return vi.fn(async (_id: string) => {
		if (answer instanceof Error) {
			throw answer;
		}
		return answer;
	});
}

/** Output readers holding no stream of any build. */
function noOutput(): OutputReaders {
	return { stream: vi.fn(async () => null), events: vi.fn(async () => ({ events: [], next: null })) };
}

async function show(value: Builds, cancel = canceller(), output = noOutput(), linked?: string) {
	const sub = subscription();
	const view = render(BuildsPage, { subscribe: sub.subscribe, cancel, output, now: () => NOW, linked });
	await sub.connect({ state: 'open' });
	await sub.send(value);
	return { ...sub, cancel, output, view };
}

const card = (name: string) => screen.getByRole('region', { name });
const rows = (list: HTMLElement) => within(list).getAllByRole('listitem').map((li) => li.textContent?.replace(/\s+/g, ' ').trim());

describe('BuildsPage', () => {
	it("shows a queue's running, pending and recent builds", async () => {
		await show(builds({ snapshot: snapshot({ queues: [BUSY] }) }));
		const busy = card('puckdb hollingsworth');
		expect(rows(within(busy).getByRole('list', { name: 'Running' }))).toEqual([
			'running main 0123456 started 5m ago api · eric image-build-puckdb-run-1 Output Cancel'
		]);
		expect(rows(within(busy).getByRole('list', { name: 'Pending' }))).toEqual([
			'queued main 89abcde queued 2m ago push · github:eric Cancel',
			'waiting main 0123456 queued 10m ago api · eric · due in 5m · attempt 2 · +2 merged quiet window until Dec 9, 2026, 12:05 UTC (in 5m) Cancel'
		]);
		expect(rows(within(busy).getByRole('list', { name: 'Recent' }))).toEqual([
			'succeeded main 0123456 finished 2h ago api · eric · took 9m pin PR',
			'failed main finished 4h ago api · eric push: denied'
		]);
		expect(within(busy).getByText('Recent (2)').tagName).toBe('SUMMARY');
		const pin = within(busy).getByRole('link', { name: 'pin PR' });
		expect(pin.getAttribute('href')).toBe('https://github.com/sperano/hollingsworth/pull/900');
		expect(pin.getAttribute('rel')).toBe('noopener noreferrer');
		const sha = within(busy).getAllByText('0123456')[0];
		expect(sha.getAttribute('title')).toBe(RUNNING.sha);
		const age = within(busy).getByText('started 5m ago');
		expect(age.tagName).toBe('TIME');
		expect(age.getAttribute('datetime')).toBe(RUNNING.startedAt);
		expect(within(busy).getAllByRole('button', { name: /^Cancel build/ }).map((b) => b.getAttribute('aria-label'))).toEqual([
			'Cancel build run-1',
			'Cancel build pend-1',
			'Cancel build pend-2'
		]);
	});

	it('says an idle queue is idle, with its last result, and lists active queues first', async () => {
		await show(builds({ snapshot: snapshot({ queues: [EMPTY, IDLE, BUSY] }) }));
		expect(screen.getAllByRole('region').flatMap((r) => r.getAttribute('aria-label') ?? [])).toEqual([
			'puckdb hollingsworth',
			'sillage hollingsworth',
			'vigie hollingsworth'
		]);
		expect(within(card('vigie hollingsworth')).getByText(/^Idle/).textContent?.replace(/\s+/g, ' ')).toBe('Idle · last succeeded 2h ago');
		expect(within(card('sillage hollingsworth')).getByText(/^Idle/).textContent?.trim()).toBe('Idle');
		expect(within(card('vigie hollingsworth')).queryByRole('list', { name: 'Running' })).toBeNull();
		expect(within(card('vigie hollingsworth')).queryByRole('list', { name: 'Pending' })).toBeNull();
		expect(within(card('sillage hollingsworth')).queryByText(/^Recent/)).toBeNull();
	});

	it('says when fonderie lists no queue', async () => {
		await show(builds({ snapshot: snapshot({ queues: [] }) }));
		expect(screen.getByText('fonderie lists no queues.')).toBeTruthy();
	});

	it("shows the builders' health", async () => {
		await show(
			builds({
				snapshot: snapshot({
					builders: [
						builder(),
						builder({ platform: 'linux/arm64', state: 'unreachable', workers: 0, since: '2026-12-09T11:50:00Z', error: 'context deadline exceeded' })
					]
				})
			})
		);
		const list = within(screen.getByRole('region', { name: 'Builders' })).getByRole('list');
		expect(rows(list)).toEqual(['amd64 healthy since 4h ago 1 worker', 'arm64 unreachable since 10m ago context deadline exceeded']);
		expect(within(list).getByText('unreachable').className).toContain('danger');
		expect(within(list).getByText('healthy').className).toContain('success');
	});

	it.each([
		[null, 'fonderie does not probe its builders.'],
		[[], 'No probe has finished yet.']
	])('says builders %o as %s', async (list, text) => {
		await show(builds({ snapshot: snapshot({ builders: list }) }));
		expect(within(screen.getByRole('region', { name: 'Builders' })).getByText(text)).toBeTruthy();
	});

	it('updates from the subscription without a reload', async () => {
		const { send, subscribe } = await show(builds({ snapshot: snapshot({ queues: [queue({ pending: [QUEUED] })] }) }));
		expect(within(card('puckdb hollingsworth')).getByRole('list', { name: 'Pending' })).toBeTruthy();
		await send(builds({ snapshot: snapshot({ queues: [queue({ running: { ...QUEUED, state: 'running', startedAt: '2026-12-09T11:59:30Z' } })] }) }));
		const live = card('puckdb hollingsworth');
		expect(within(live).queryByRole('list', { name: 'Pending' })).toBeNull();
		expect(rows(within(live).getByRole('list', { name: 'Running' }))[0]).toContain('started just now');
		expect(subscribe).toHaveBeenCalledTimes(1);
		expect(screen.getByRole('status').textContent).toBe('Live');
	});

	it('shows the down banner and marks the last snapshot stale, without cancel', async () => {
		const { send } = await show(builds({ snapshot: snapshot({ queues: [BUSY] }) }));
		expect(screen.queryByRole('alert')).toBeNull();
		expect(screen.queryByText('stale')).toBeNull();
		await send(builds({ status: 'DOWN', downSince: '2026-12-09T11:59:00Z', snapshot: snapshot({ queues: [BUSY] }) }));
		const banner = screen.getByRole('alert');
		expect(banner.textContent?.replace(/\s+/g, ' ').trim()).toMatch(
			/^fonderie down since .+\. What follows is its last snapshot, no longer live\.$/
		);
		expect(banner.querySelector('time')?.getAttribute('datetime')).toBe('2026-12-09T11:59:00Z');
		expect(screen.getByText('stale').className).toBe('chip warning');
		expect(screen.getByText('stale').closest('.snapshot')?.classList.contains('stale')).toBe(true);
		expect(screen.queryAllByRole('button', { name: /^Cancel build/ })).toEqual([]);
		expect(screen.getByRole('status').textContent).toBe('fonderie down');
		await send(builds({ snapshot: snapshot({ queues: [BUSY] }) }));
		expect(screen.queryByRole('alert')).toBeNull();
		expect(screen.queryByText('stale')).toBeNull();
	});

	it('says when fonderie is down before any snapshot', async () => {
		await show(builds({ status: 'DOWN', downSince: '2026-12-09T11:59:00Z', snapshot: null }));
		expect(screen.getByRole('alert').textContent).toContain('Gordon has no snapshot of it yet.');
		expect(screen.queryByText("Waiting for fonderie's first snapshot…")).toBeNull();
	});

	it('shows the down banner without a time when fonderie gives none', async () => {
		await show(builds({ status: 'DOWN', downSince: null, snapshot: snapshot({ queues: [BUSY] }) }));
		const banner = screen.getByRole('alert');
		expect(banner.textContent?.replace(/\s+/g, ' ').trim()).toBe(
			'fonderie down. What follows is its last snapshot, no longer live.'
		);
		expect(banner.querySelector('time')).toBeNull();
		expect(screen.getByText('stale').className).toBe('chip warning');
	});

	it("marks the snapshot stale while Gordon's own stream is lost", async () => {
		const { connect } = await show(builds({ snapshot: snapshot({ queues: [BUSY] }) }));
		await connect({ state: 'retrying', error: 'Gordon is unreachable', retryInMs: 2000 });
		expect(screen.getByText('stale')).toBeTruthy();
		expect(screen.queryByRole('alert')).toBeNull();
		expect(screen.getByRole('status').textContent).toBe('Reconnecting in 2s: Gordon is unreachable');
		expect(screen.queryAllByRole('button', { name: /^Cancel build/ })).toEqual([]);
	});

	it('waits for the first snapshot while fonderie is connecting', async () => {
		const sub = subscription();
		render(BuildsPage, { subscribe: sub.subscribe, cancel: canceller(), output: noOutput(), now: () => NOW });
		expect(screen.getByRole('status').textContent).toBe('Connecting…');
		await sub.connect({ state: 'open' });
		await sub.send(builds({ status: 'CONNECTING', snapshot: null }));
		expect(screen.getByText("Waiting for fonderie's first snapshot…")).toBeTruthy();
		expect(screen.getByRole('status').textContent).toBe('Connected');
	});

	it('says the builds are off', async () => {
		const sub = await show(builds({ status: 'OFF', snapshot: null }));
		await sub.connect({ state: 'closed' });
		expect(screen.getByText('The builds are off: this deployment configures no fonderie.')).toBeTruthy();
		expect(screen.getByRole('status').textContent).toBe('Off');
	});

	it('stops the subscription when it goes', async () => {
		const { stop, view } = await show(builds());
		view.unmount();
		expect(stop).toHaveBeenCalledTimes(1);
	});
});

describe('BuildsPage cancel', () => {
	const PAGE = builds({ snapshot: snapshot({ queues: [BUSY] }) });

	async function confirmCancel(answer: CancelResult | Error, id = 'pend-1') {
		const page = await show(PAGE, canceller(answer));
		await fireEvent.click(screen.getByRole('button', { name: `Cancel build ${id}` }));
		const confirm = screen.getByRole('button', { name: 'Confirm' });
		expect(document.activeElement).toBe(confirm);
		expect(screen.getByRole('group', { name: `Cancel build ${id}?` })).toBeTruthy();
		await fireEvent.click(confirm);
		await act(() => Promise.resolve());
		return page;
	}

	it.each([
		[cancelResult(), 'Build pend-1 cancelled.', 'success'],
		[cancelResult({ outcome: 'NOT_CANCELLABLE', message: 'build finished', state: 'succeeded' }), 'Build pend-1 already finished (succeeded).', 'warning'],
		[cancelResult({ outcome: 'NOT_FOUND', message: 'no build pend-1' }), 'Build pend-1 not found.', 'warning']
	])('confirms, sends the cancel and shows %o', async (answer, text, tone) => {
		const { cancel } = await confirmCancel(answer);
		expect(cancel.mock.calls).toEqual([['pend-1']]);
		const notice = within(card('puckdb hollingsworth')).getByText(text);
		expect(notice.className).toContain(tone);
		expect(screen.queryByRole('button', { name: 'Confirm' })).toBeNull();
		await fireEvent.click(within(notice).getByRole('button', { name: 'Dismiss' }));
		expect(screen.queryByText(text)).toBeNull();
	});

	it('shows a failed cancel', async () => {
		await confirmCancel(new Error('fonderie unavailable'), 'run-1');
		expect(screen.getByText('Could not cancel build run-1: fonderie unavailable').className).toContain('danger');
	});

	it('says the cancel is on its way until fonderie answers', async () => {
		let answer!: (r: CancelResult) => void;
		const cancel = vi.fn(() => new Promise<CancelResult>((r) => (answer = r)));
		await show(PAGE, cancel);
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel build run-1' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Confirm' }));
		expect(screen.getByText('Cancelling…')).toBeTruthy();
		expect(screen.queryByRole('button', { name: 'Cancel build run-1' })).toBeNull();
		await act(() => answer(cancelResult()));
		expect(screen.queryByText('Cancelling…')).toBeNull();
		expect(screen.getByText('Build run-1 cancelled.')).toBeTruthy();
	});

	it("keeps each build's outcome when cancels in one queue are answered together", async () => {
		const answers = new Map<string, (r: CancelResult) => void>();
		const cancel = vi.fn((id: string) => new Promise<CancelResult>((r) => answers.set(id, r)));
		await show(PAGE, cancel);
		for (const id of ['run-1', 'pend-1']) {
			await fireEvent.click(screen.getByRole('button', { name: `Cancel build ${id}` }));
			await fireEvent.click(screen.getByRole('button', { name: 'Confirm' }));
		}
		expect(cancel.mock.calls).toEqual([['run-1'], ['pend-1']]);
		await act(() => answers.get('pend-1')!(cancelResult({ outcome: 'NOT_FOUND', message: 'no build pend-1' })));
		await act(() => answers.get('run-1')!(cancelResult()));
		const notices = within(card('puckdb hollingsworth'))
			.getAllByRole('status')
			.map((n) => n.firstChild?.textContent?.trim());
		expect(notices).toEqual(['Build pend-1 not found.', 'Build run-1 cancelled.']);
		await fireEvent.click(within(screen.getByText('Build run-1 cancelled.')).getByRole('button', { name: 'Dismiss' }));
		expect(screen.queryByText('Build run-1 cancelled.')).toBeNull();
		expect(screen.getByText('Build pend-1 not found.')).toBeTruthy();
	});

	it.each([
		['Keep', () => fireEvent.click(screen.getByRole('button', { name: 'Keep' }))],
		['Escape', () => fireEvent.keyDown(screen.getByRole('button', { name: 'Confirm' }), { key: 'Escape' })]
	])('keeps the build with %s and gives the focus back', async (_how, keep) => {
		const { cancel } = await show(PAGE);
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel build pend-2' }));
		await keep();
		expect(screen.queryByRole('button', { name: 'Confirm' })).toBeNull();
		expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Cancel build pend-2' }));
		expect(cancel).not.toHaveBeenCalled();
	});

	it("opens and hides a build's output, read by its Task name; a build without a Task has none", async () => {
		const { output } = await show(builds({ snapshot: snapshot({ queues: [BUSY] }) }));
		const toggle = screen.getByRole('button', { name: 'Output' });
		expect(screen.getAllByRole('button', { name: 'Output' })).toHaveLength(1);
		expect(toggle.getAttribute('aria-expanded')).toBe('false');
		await fireEvent.click(toggle);
		await act(() => new Promise((r) => setTimeout(r, 0)));
		expect(output.stream).toHaveBeenCalledWith('image-build-puckdb-run-1');
		expect(screen.getByLabelText('Output of image-build-puckdb-run-1')).toBeTruthy();
		const hide = screen.getByRole('button', { name: 'Hide output' });
		expect(hide.getAttribute('aria-expanded')).toBe('true');
		await fireEvent.click(hide);
		expect(screen.queryByLabelText('Output of image-build-puckdb-run-1')).toBeNull();
	});

	it("marks the build a link names, opens its recent list, scrolls to it and shows its output", async () => {
		const scroll = vi.spyOn(Element.prototype, 'scrollIntoView');
		onTestFinished(() => scroll.mockRestore());
		const done = build({ ...SUCCEEDED, taskName: 'image-build-puckdb-done-1' });
		const { output, view } = await show(
			builds({ snapshot: snapshot({ queues: [queue({ running: RUNNING, finished: [done, FAILED] })] }) }),
			canceller(),
			noOutput(),
			'done-1'
		);
		const marked = view.container.querySelectorAll('li.build.linked');
		expect([...marked].map((li) => li.getAttribute('data-id'))).toEqual(['done-1']);
		expect(scroll.mock.calls).toEqual([[{ block: 'center' }]]);
		expect(scroll.mock.contexts).toEqual([marked[0]]);
		expect(view.container.querySelector('details')?.open).toBe(true);
		expect(output.stream).toHaveBeenCalledTimes(1);
		expect(output.stream).toHaveBeenCalledWith('image-build-puckdb-done-1');
		expect(screen.getByRole('button', { name: 'Hide output' })).toBeTruthy();
	});

	it('marks a linked running build and leaves the recent list closed', async () => {
		const { output, view } = await show(builds({ snapshot: snapshot({ queues: [BUSY] }) }), canceller(), noOutput(), 'run-1');
		expect([...view.container.querySelectorAll('li.build.linked')].map((li) => li.getAttribute('data-id'))).toEqual(['run-1']);
		expect(view.container.querySelector('details')?.open).toBe(false);
		expect(output.stream).toHaveBeenCalledWith('image-build-puckdb-run-1');
	});

	it('marks and scrolls to nothing for a linked build the snapshot does not hold, or without one', async () => {
		const scroll = vi.spyOn(Element.prototype, 'scrollIntoView');
		onTestFinished(() => scroll.mockRestore());
		for (const linked of ['gone-1', undefined]) {
			const { output, view } = await show(builds({ snapshot: snapshot({ queues: [BUSY] }) }), canceller(), noOutput(), linked);
			expect(view.container.querySelector('li.build.linked')).toBeNull();
			expect(view.container.querySelector('details')?.open).toBe(false);
			expect(output.stream).not.toHaveBeenCalled();
			expect(scroll).not.toHaveBeenCalled();
			view.unmount();
		}
	});
});
