// The thread page's block for a run that started with no output stored
// yet: its pod, the reads of the runs until the pod is named, and the
// run's output in its place once the follower stores it.
import { act, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import TaskPage from './TaskPage.svelte';
import { FakeSource } from './taskstream.fake';
import type { RunSummary, Thread, ThreadSide } from './thread';
import { entry, stream, thread } from './thread.fixture';

const POLL_MS = 20;
const RUN = 'vik-1001-impl';

const started = (id: number) =>
	entry(id, { source: 'gordon', kind: 'run_event', author: 'claude-opus', detail: 'started', ref: RUN, body: '' });

function runOf(state: string, pod: string | null): RunSummary {
	return { name: RUN, family: 'task-implement', agent: 'claude-opus', state, phase: null, restartable: true, generation: 1,
		createdAt: '2026-12-06T12:00:00Z', updatedAt: '2026-12-06T12:00:00Z', pod };
}

function setup(t: Thread, podPollLimitMs = POLL_MS * 1000) {
	const sources: FakeSource[] = [];
	const { entries, truncated, ...side } = t;
	void entries;
	void truncated;
	const now: { side: ThreadSide } = { side };
	const loadSide = vi.fn(async () => now.side);
	render(TaskPage, {
		id: '1',
		load: async () => t,
		loadSide,
		loadEvents: async () => ({ events: [], next: null }),
		openSource: (url: string) => {
			const s = new FakeSource(url);
			sources.push(s);
			return s;
		},
		defer: (render: () => void) => render(),
		podPollMs: POLL_MS,
		podPollLimitMs
	});
	const emit = (type: string, value: unknown) => act(() => sources[sources.length - 1].emit(type, value));
	return { now, loadSide, emit };
}

async function settle(ms = 0) {
	await act(() => new Promise((r) => setTimeout(r, ms)));
}

const block = () => screen.getByRole('region', { name: `Run ${RUN}` });

describe('TaskPage, a run waiting for its output', () => {
	it('shows its pod where it started, then its output once stored', async () => {
		const { emit, loadSide } = setup(thread({ entries: [entry(1), started(2)], runs: [runOf('active', 'pod-x2k9p')] }));
		await settle();
		expect(within(block()).getByText('waiting for output')).toBeTruthy();
		expect(within(block()).getByText('pod-x2k9p').tagName).toBe('CODE');
		await settle(POLL_MS * 3);
		expect(loadSide).not.toHaveBeenCalled();
		await emit('run', stream('aa'));
		expect(within(block()).getByText('live')).toBeTruthy();
		expect(within(block()).queryByText('waiting for output')).toBeNull();
	});

	it('reads the runs again until its pod is named', async () => {
		const { now, loadSide } = setup(thread({ entries: [started(1)], runs: [runOf('active', null)] }));
		await settle();
		expect(within(block()).getByText('Its pod is not known yet.')).toBeTruthy();
		await settle(POLL_MS * 3);
		expect(loadSide).toHaveBeenCalled();
		now.side = { ...now.side, runs: [runOf('active', 'pod-x2k9p')] };
		await settle(POLL_MS * 3);
		expect(within(block()).getByText('pod-x2k9p')).toBeTruthy();
		const reads = loadSide.mock.calls.length;
		await settle(POLL_MS * 3);
		expect(loadSide.mock.calls.length).toBe(reads);
	});

	it('stops reading the runs at the poll limit when no pod is ever named', async () => {
		vi.useFakeTimers();
		try {
			const { loadSide } = setup(thread({ entries: [started(1)], runs: [runOf('active', null)] }), POLL_MS * 2);
			await act(() => vi.advanceTimersByTimeAsync(POLL_MS * 4));
			const reads = loadSide.mock.calls.length;
			expect(reads).toBeGreaterThan(0);
			await act(() => vi.advanceTimersByTimeAsync(POLL_MS * 4));
			expect(loadSide.mock.calls.length).toBe(reads);
			expect(within(block()).getByText('Its pod is not known yet.')).toBeTruthy();
		} finally {
			vi.useRealTimers();
		}
	});

	it('shows nothing for a finished run with no output stored', async () => {
		setup(thread({ entries: [entry(1), started(2)], runs: [runOf('finished', null)] }));
		await settle();
		expect(screen.queryByRole('region', { name: `Run ${RUN}` })).toBeNull();
	});
});
