// The task page's Plan, beside Dispatch in the command row as on the
// board card of a saved idea: offered where planNowOffered says, sent
// with planNow (no text), then no longer offered while Dispatch stays until
// a start is requested (the worker's start supersedes the request); the
// planning panel shows the new request, never a stale outcome from an
// earlier one.
import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fakeApi } from './newtask.fixture';
import { CREATED_NOTICE_MS } from './newtaskoutcome';
import type { CommandsApi, Outcome, Receipt } from './commands';
import type { PlanningActivity } from './planning';
import TaskPage from './TaskPage.svelte';
import { FakeSource } from './taskstream.fake';
import type { RunSummary, Thread, ThreadSide } from './thread';
import { thread } from './thread.fixture';

const POLL_MS = 5;

const receipt = (command: string): Receipt => ({ task: '1', command, duplicate: false });

function activity(over: Partial<PlanningActivity> = {}): PlanningActivity {
	return { state: 'WAITING_FOR_SESSION', reason: null, requestedAt: '2026-12-28T00:00:00Z', updatedAt: '2026-12-28T00:00:00Z', baseRevision: 0, ...over };
}

/** A saved idea: a backlog do task never planned, unless over says otherwise. */
function idea(over: Partial<Thread> = {}, task: Partial<Thread['task']> = {}): Thread {
	return thread({ ...over, task: { ...thread().task, status: 'BACKLOG', ...task } });
}

/** Renders t's page; tasks' options name gordon (thread's project) with an ask lane, wiki without. */
function setup(t: Thread, outcomes: Record<string, Outcome> = {}, tasks = fakeApi().api) {
	const { entries, truncated, ...side } = t;
	void entries;
	void truncated;
	const now: { side: ThreadSide } = { side };
	const commands: CommandsApi = {
		sendMessage: vi.fn(async () => receipt('do')),
		retract: vi.fn(async () => receipt('retract')),
		command: vi.fn(async (c) => receipt(c)),
		setAgent: vi.fn(async () => receipt('set-agent')),
		setResources: vi.fn(async () => receipt('set-resources')),
		setAccount: vi.fn(async () => receipt('set-account')),
		moveTask: vi.fn(async () => receipt('move')),
		setMode: vi.fn(async () => receipt('set-mode')),
		approvePlan: vi.fn(async () => receipt('approve-plan')),
		keepPlan: vi.fn(async () => receipt('keep-plan')),
		planNow: vi.fn(async () => receipt('plan-now')),
		cancelPlanning: vi.fn(async () => receipt('cancel-planning')),
		outcome: vi.fn(async (_id: string, key: string) => outcomes[key] ?? { state: 'waiting' })
	};
	let n = 0;
	render(TaskPage, {
		id: '1',
		load: async () => t,
		loadSide: async () => now.side,
		loadEvents: async () => ({ events: [], next: null }),
		openSource: (url: string) => new FakeSource(url),
		defer: (render: () => void) => render(),
		commands,
		tasks,
		newKey: () => `k${++n}`,
		outcomePollMs: POLL_MS,
		relationPollMs: POLL_MS
	});
	return { commands, now, tasks };
}

const tick = (ms = 0) => act(() => vi.advanceTimersByTimeAsync(ms));
const planNowButton = () => screen.queryByRole('button', { name: 'Plan' });
const startButton = () => screen.queryByRole('button', { name: 'Dispatch' });
const sentList = () => screen.queryByRole('list', { name: 'Commands sent' });

function runOf(state: string): RunSummary {
	return {
		name: 'run-1',
		family: 'task-implement',
		agent: 'claude-opus',
		state,
		phase: null,
		restartable: true,
		generation: 1,
		createdAt: '2026-12-06T12:00:00Z',
		updatedAt: '2026-12-06T12:00:00Z',
		pod: null
	};
}

describe('TaskPage Plan', () => {
	afterEach(() => {
		cleanup();
		vi.useRealTimers();
	});

	it('offers Plan before Dispatch on a saved idea, as the board card does', async () => {
		vi.useFakeTimers();
		setup(idea());
		await tick();
		const plan = planNowButton()!;
		const start = startButton()!;
		expect(plan.parentElement).toBe(start.parentElement);
		expect(plan.nextElementSibling).toBe(start);
	});

	it('offers Plan again once the last request was superseded', async () => {
		vi.useFakeTimers();
		setup(idea({ planning: activity({ state: 'SUPERSEDED', reason: 'cancelled' }) }));
		await tick();
		expect(planNowButton()).not.toBeNull();
	});

	it.each<[string, Thread]>([
		['an ops task', idea({}, { mode: 'OPS' })],
		['a task of a project with no ask lane', idea({}, { project: 'wiki' })],
		['a task with a recorded run', idea({ runs: [runOf('failed')] })],
		[
			'a task whose plan is approved',
			idea({
				planApproval: {
					revision: 1,
					approvedAt: '2026-12-28T00:00:00Z',
					resolved: [],
					applied: true,
					originalTitle: null,
					originalDescription: null,
					originalDescriptionFormat: null
				}
			})
		],
		['a task whose request failed', idea({ planning: activity({ state: 'FAILED', reason: 'turn-ended' }) })],
		['a running task', thread()]
	])('offers no Plan on %s', async (_name, t) => {
		vi.useFakeTimers();
		setup(t);
		await tick();
		expect(planNowButton()).toBeNull();
	});

	it('offers no Plan while the project options cannot be read, Dispatch still', async () => {
		vi.useFakeTimers();
		const tasks = fakeApi().api;
		tasks.options.mockRejectedValue(new Error('boom'));
		setup(idea(), {}, tasks);
		await tick();
		expect(tasks.options).toHaveBeenCalledTimes(1);
		expect(planNowButton()).toBeNull();
		expect(startButton()).not.toBeNull();
	});

	it('reads no project options for a task Plan cannot apply to anyway', async () => {
		vi.useFakeTimers();
		const tasks = fakeApi().api;
		setup(thread(), {}, tasks);
		await tick();
		expect(tasks.options).not.toHaveBeenCalled();
	});

	it.each<PlanningActivity['state']>(['WAITING_FOR_SESSION', 'PLANNING'])(
		'offers Dispatch but no Plan while a request is %s',
		async (state) => {
			vi.useFakeTimers();
			setup(idea({ planning: activity({ state }) }));
			await tick();
			expect(planNowButton()).toBeNull();
			expect(startButton()).not.toBeNull();
			expect(screen.getByRole('button', { name: 'Cancel planning' })).not.toBeNull();
		}
	);

	it.each<PlanningActivity['state']>(['NEEDS_YOUR_ANSWER', 'PLAN_READY'])(
		'offers Dispatch but no Plan on a task its %s request holds waiting on you',
		async (state) => {
			vi.useFakeTimers();
			setup(idea({ planning: activity({ state }) }, { status: 'WAITING_ON_YOU' }));
			await tick();
			expect(planNowButton()).toBeNull();
			expect(startButton()).not.toBeNull();
		}
	);

	it('offers no Dispatch on a task waiting on you whose work has a recorded run', async () => {
		vi.useFakeTimers();
		setup(idea({ planning: activity({ state: 'PLAN_READY' }), runs: [runOf('finished')] }, { status: 'WAITING_ON_YOU' }));
		await tick();
		expect(startButton()).toBeNull();
	});

	it('offers no Dispatch on a task waiting on you with no answered request', async () => {
		vi.useFakeTimers();
		setup(idea({}, { status: 'WAITING_ON_YOU' }));
		await tick();
		expect(startButton()).toBeNull();
	});

	it('offers no Dispatch on an archived task its answered request holds waiting on you', async () => {
		vi.useFakeTimers();
		setup(idea({ planning: activity({ state: 'PLAN_READY' }) }, { status: 'WAITING_ON_YOU', archived: true }));
		await tick();
		expect(startButton()).toBeNull();
	});

	it('sends startTask from the Dispatch kept after Plan, then offers neither', async () => {
		vi.useFakeTimers();
		const { commands } = setup(idea(), { k1: { state: 'recorded' }, k2: { state: 'recorded' } });
		await tick();
		await fireEvent.click(planNowButton()!);
		await tick(POLL_MS);
		await fireEvent.click(startButton()!);
		expect(commands.command).toHaveBeenCalledWith('startTask', '1', 'k2');
		await tick(POLL_MS);
		expect(planNowButton()).toBeNull();
		expect(startButton()).toBeNull();
	});

	it('sends planNow with no text, then shows the request under way offering Dispatch alone', async () => {
		vi.useFakeTimers();
		const { commands, now } = setup(idea(), { k1: { state: 'recorded' } });
		await tick();
		await fireEvent.click(planNowButton()!);
		expect(commands.planNow).toHaveBeenCalledTimes(1);
		expect(commands.planNow).toHaveBeenCalledWith('1', 'k1', null);
		expect(commands.command).not.toHaveBeenCalled();
		// Gordon records it; the page's next read finds the request waiting.
		now.side = { ...now.side, planning: activity() };
		await tick(POLL_MS);
		expect(within(sentList()!).getByRole('status').textContent).toBe('done');
		expect(planNowButton()).toBeNull();
		expect(startButton()).not.toBeNull();
		expect(screen.getByRole('heading', { name: 'Planning' })).not.toBeNull();
		// Its line gone, the request still pending: Plan does not come back.
		await tick(CREATED_NOTICE_MS);
		expect(sentList()).toBeNull();
		expect(planNowButton()).toBeNull();
		expect(startButton()).not.toBeNull();
	});

	it('shows why Gordon refused it, and offers it again', async () => {
		vi.useFakeTimers();
		setup(idea(), { k1: { state: 'refused', unchanged: false, reason: 'ask-off' } });
		await tick();
		await fireEvent.click(planNowButton()!);
		await tick(POLL_MS);
		expect(within(sentList()!).getByRole('alert').textContent).toBe('refused: ask-off');
		expect(planNowButton()).not.toBeNull();
		expect(startButton()).not.toBeNull();
	});

	it('shows a new request from the row fresh, not trailed by the panel’s earlier cancel', async () => {
		vi.useFakeTimers();
		const { commands, now } = setup(idea({ planning: activity() }), {
			k1: { state: 'recorded' },
			k2: { state: 'recorded' }
		});
		await tick();
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel planning' }));
		expect(commands.cancelPlanning).toHaveBeenCalledWith('1', 'k1');
		now.side = { ...now.side, planning: activity({ state: 'SUPERSEDED', reason: 'cancelled' }) };
		await tick(POLL_MS);
		await tick(POLL_MS);
		await fireEvent.click(planNowButton()!);
		expect(commands.planNow).toHaveBeenCalledWith('1', 'k2', null);
		now.side = { ...now.side, planning: activity({ requestedAt: '2026-12-28T00:05:00Z', updatedAt: '2026-12-28T00:05:00Z', baseRevision: 0 }) };
		await tick(POLL_MS);
		await tick(POLL_MS);
		expect(screen.getByRole('heading', { name: 'Planning' })).not.toBeNull();
		expect(screen.queryByText('Planning cancelled.')).toBeNull();
		expect((screen.getByRole('button', { name: 'Cancel planning' }) as HTMLButtonElement).disabled).toBe(false);
	});
});
