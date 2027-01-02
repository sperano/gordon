import { act, fireEvent, render, screen } from '@testing-library/svelte';
import type { ComponentProps } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import BoardDrawer from './BoardDrawer.svelte';
import { pullRequest, summary } from './board.fixture';
import { projectDefaults } from './boardaction';
import type { CommandsApi, Receipt } from './commands';
import { STORED_OUTCOME_POLL_MS } from './outbox.svelte';
import type { PlanningActivity } from './planning';

function fakeApi(over: Partial<CommandsApi> = {}): CommandsApi {
	const unused = () => Promise.reject(new Error('not used by the drawer'));
	return {
		sendMessage: unused,
		retract: unused,
		command: async (command) => ({ task: '1', command, duplicate: false }),
		setAgent: unused,
		setResources: unused,
		setAccount: unused,
		moveTask: unused,
		setMode: unused,
		approvePlan: unused,
		keepPlan: unused,
		planNow: unused,
		cancelPlanning: unused,
		outcome: async () => ({ state: 'waiting' }),
		...over
	};
}

const DEFAULTS = projectDefaults([
	{
		project: 'gordon',
		defaultAgent: 'claude-opus',
		defaultMode: 'DO',
		defaultEffort: 'high',
		modes: ['DO'],
		opsTargets: [],
		defaultAutoMerge: false,
		agents: [],
		cores: [{ name: 'standard', cores: 2, default: true }],
		memory: [{ name: 'standard', memory: '8Gi', default: true }]
	}
]);

function renderDrawer(over: Partial<ComponentProps<typeof BoardDrawer>> = {}) {
	const onrecorded = vi.fn();
	const onclose = vi.fn();
	let n = 0;
	render(BoardDrawer, {
		task: summary({ title: 'Improve search' }),
		parent: undefined,
		pullRequests: [],
		planning: undefined,
		blocker: undefined,
		defaults: DEFAULTS,
		api: fakeApi(),
		newKey: () => `key-${++n}`,
		onrecorded,
		onclose,
		...over
	});
	return { onrecorded, onclose };
}

beforeEach(() => {
	vi.useFakeTimers();
});

afterEach(() => {
	vi.useRealTimers();
});

async function settle() {
	await act(() => vi.advanceTimersByTimeAsync(0));
}

describe('BoardDrawer', () => {
	it('titles itself and shows the resolved agent, effort and resources', async () => {
		renderDrawer({ task: summary({ project: 'gordon', title: 'Improve search' }) });
		await settle();
		expect(screen.getByRole('heading', { name: 'Improve search' })).toBeTruthy();
		expect(screen.getByText('claude-opus · high · 2 cores · 8Gi')).toBeTruthy();
	});

	it("shows a subtask's parent", async () => {
		renderDrawer({ parent: { id: '9', title: 'Epic' } });
		await settle();
		expect(screen.getByText('Subtask of Epic')).toBeTruthy();
	});

	it("says a Queued task starts when its open blocker is done", async () => {
		renderDrawer({ task: summary({ status: 'QUEUED' }), blocker: { id: '9', title: 'Foundation' } });
		await settle();
		expect(screen.getByText('Starts when Foundation is done.')).toBeTruthy();
	});

	it('names what blocks a Backlog task and offers Start when unblocked instead of Dispatch', async () => {
		renderDrawer({ task: summary({ status: 'BACKLOG', openBlockers: 1 }), blocker: { id: '9', title: 'Foundation' } });
		await settle();
		expect(screen.getByText('Blocked by Foundation: start it to have it run once its blockers are done.')).toBeTruthy();
		expect(screen.getByRole('button', { name: 'Start when unblocked' })).toBeTruthy();
		expect(screen.queryByRole('button', { name: 'Dispatch' })).toBeNull();
	});

	it('reads a Queued task with no blocker as waiting for an execution slot', async () => {
		renderDrawer({ task: summary({ status: 'QUEUED' }) });
		await settle();
		expect(screen.getByText('Waiting for an execution slot. No pod is running yet.')).toBeTruthy();
	});

	it('withholds Dispatch and warns while a plan is ready for review: never an unseen approval by drag', async () => {
		// BACKLOG offers Dispatch on its own (unlike WAITING_ON_YOU, already
		// STARTED): only planBlocksStart's filter can be hiding it here.
		const planning: PlanningActivity = { state: 'PLAN_READY', reason: null, requestedAt: '2026-12-06T10:00:00Z', updatedAt: '2026-12-06T10:00:00Z', baseRevision: 0 };
		renderDrawer({ task: summary({ status: 'BACKLOG' }), planning });
		await settle();
		expect(screen.getByText('A plan is ready for review: review it on the task page before starting.')).toBeTruthy();
		expect(screen.queryByRole('button', { name: 'Dispatch' })).toBeNull();
	});

	it('offers Dispatch, both close buttons, as on the task page, for an open task', async () => {
		renderDrawer({ task: summary({ status: 'BACKLOG' }) });
		await settle();
		expect(screen.getByRole('button', { name: 'Dispatch' })).toBeTruthy();
		expect(screen.getByRole('button', { name: 'Close as done' })).toBeTruthy();
		expect(screen.getByRole('button', { name: "Close as won't do" })).toBeTruthy();
		expect(screen.queryByRole('button', { name: 'Cancel' })).toBeNull();
	});

	it('offers Cancel for a Running task, with its existing confirmation text', async () => {
		renderDrawer({ task: summary({ status: 'RUNNING' }) });
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
		expect(screen.getByRole('alert').textContent).toContain("Cancel this task's run? Its work so far stays on the branch.");
	});

	it('sends a command and shows it recorded once commandOutcome agrees, then tells the board to read again', async () => {
		const command = vi.fn(async (c: string) => ({ task: '1', command: c, duplicate: false }) as Receipt);
		const outcome = vi.fn(async () => ({ state: 'recorded' as const }));
		const { onrecorded } = renderDrawer({ task: summary({ status: 'BACKLOG' }), api: fakeApi({ command, outcome }) });
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Dispatch' }));
		await settle();
		expect(command).toHaveBeenCalledWith('startTask', '1', 'key-1');
		await act(() => vi.advanceTimersByTimeAsync(STORED_OUTCOME_POLL_MS));
		expect(outcome).toHaveBeenCalledWith('1', 'key-1');
		expect(screen.getByText('done')).toBeTruthy();
		expect(onrecorded).toHaveBeenCalledTimes(1);
	});

	it('calls onclose from its own close button', async () => {
		const { onclose } = renderDrawer();
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Close' }));
		expect(onclose).toHaveBeenCalledTimes(1);
	});

	it('shows the pull request chip, linking it, and no View PR action', () => {
		const pr = pullRequest('sperano/gordon', 7);
		renderDrawer({ task: summary({ status: 'REVIEW' }), pullRequests: [pr] });
		expect(screen.getByRole('link', { name: 'sperano/gordon#7' }).getAttribute('href')).toBe(pr.url);
		expect(screen.queryByRole('link', { name: 'View PR' })).toBeNull();
	});

	it('shows no pull request chip for a task without one', () => {
		renderDrawer({ task: summary({ status: 'REVIEW' }), pullRequests: [] });
		expect(document.querySelector('.pull-requests')).toBeNull();
	});
});
