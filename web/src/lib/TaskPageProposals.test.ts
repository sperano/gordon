// The task page's go or no-go: a decision reads the page's surroundings
// again, and the banner or panel goes once the proposals are decided; a
// refusal its command's outcome reports stays on the page.
import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { CommandsApi, Outcome } from './commands';
import type { AgentSubtasks, Decision, OwnProposal } from './subtasks';
import TaskPage from './TaskPage.svelte';
import { FakeSource } from './taskstream.fake';
import type { Thread, ThreadSide } from './thread';
import { thread } from './thread.fixture';

const PROPOSED: OwnProposal = { id: '8', state: 'PROPOSED', parent: { id: '3', title: 'Epic' } };
const WAITING: AgentSubtasks = {
	proposals: [{ id: '1', title: 'P1', mode: 'DO', state: 'PROPOSED', task: '21', blockedBy: [], outcome: null }],
	wake: null
};

function sideOf(t: Thread): ThreadSide {
	const { entries, truncated, ...side } = t;
	void entries;
	void truncated;
	return side;
}

function setup(before: Thread, after: Thread, commands?: CommandsApi) {
	const decide = vi.fn(async (d: Decision, id: string) => ({ task: id, command: `${d}-subtasks`, duplicate: false }));
	const loadSide = vi.fn(async () => sideOf(after));
	render(TaskPage, {
		id: '1',
		load: async () => before,
		loadSide,
		loadEvents: async () => ({ events: [], next: null }),
		openSource: (url: string) => new FakeSource(url),
		defer: (r: () => void) => r(),
		decide,
		commands,
		newKey: () => 'k1',
		relationPollMs: POLL_MS
	});
	return { decide, loadSide };
}

const POLL_MS = 1_000;

async function wait() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

describe('TaskPage go or no-go', () => {
	it('hides the banner of a subtask once its proposal is decided', async () => {
		const { decide, loadSide } = setup(
			thread({ ownProposal: PROPOSED }),
			thread({ ownProposal: { ...PROPOSED, state: 'APPROVED' } })
		);
		await wait();
		await fireEvent.click(screen.getByRole('button', { name: 'Approve subtask' }));
		await wait();
		expect(decide).toHaveBeenCalledExactlyOnceWith('approve', '3', 'k1', ['8']);
		expect(loadSide).toHaveBeenCalledWith('1');
		expect(screen.queryByRole('region', { name: 'Waiting for your go' })).toBeNull();
		expect(screen.getByRole('status').textContent).toBe('1 proposal approved.');
	});

	it.each([
		['done', { status: 'DONE', archived: false }],
		["won't do", { status: 'WONT_DO', archived: false }],
		['archived', { status: 'BACKLOG', archived: true }]
	] as const)('shows no go on a subtask %s while its proposal is still proposed', async (_name, over) => {
		const t = thread({ ownProposal: PROPOSED });
		const closed = { ...t, task: { ...t.task, ...over } };
		setup(closed, closed);
		await wait();
		expect(screen.queryByRole('region', { name: 'Waiting for your go' })).toBeNull();
		expect(screen.queryByRole('button', { name: 'Approve subtask' })).toBeNull();
	});

	it('decides an archived parent\'s proposals', async () => {
		const t = thread({ agentSubtasks: WAITING });
		const archived = { ...t, task: { ...t.task, archived: true } };
		const { decide } = setup(archived, archived);
		await wait();
		const panel = screen.getByRole('region', { name: 'Agent subtasks' });
		await fireEvent.click(within(panel).getByRole('button', { name: 'Approve subtask' }));
		await wait();
		expect(decide).toHaveBeenCalledExactlyOnceWith('approve', '1', 'k1', ['1']);
	});

	it("hides a parent's panel once no proposal waits", async () => {
		const { decide } = setup(thread({ agentSubtasks: WAITING }), thread());
		await wait();
		expect(screen.getByRole('region', { name: 'Agent subtasks' })).toBeTruthy();
		await fireEvent.click(screen.getByRole('button', { name: 'Reject' }));
		await wait();
		expect(decide).toHaveBeenCalledExactlyOnceWith('reject', '1', 'k1', ['1']);
		expect(screen.queryByRole('region', { name: 'Agent subtasks' })).toBeNull();
		expect(screen.getByRole('status').textContent).toBe('1 proposal rejected.');
	});
});

describe('TaskPage go or no-go refused', () => {
	afterEach(() => {
		vi.useRealTimers();
	});

	it("asks the decision's command on the parent and says why it was refused", async () => {
		const outcome = vi.fn(
			async (): Promise<Outcome> => ({ state: 'refused', unchanged: false, reason: 'task-done' })
		);
		const commands = { outcome } as unknown as CommandsApi;
		setup(thread({ ownProposal: PROPOSED }), thread({ ownProposal: PROPOSED }), commands);
		await wait();
		vi.useFakeTimers();
		await fireEvent.click(screen.getByRole('button', { name: 'Approve subtask' }));
		await act(() => vi.advanceTimersByTimeAsync(POLL_MS));
		expect(outcome).toHaveBeenCalledWith('3', 'k1');
		expect(screen.getByRole('alert').textContent).toBe('Go for 1 proposal refused: task-done.');
		expect(screen.getByRole('region', { name: 'Waiting for your go' })).toBeTruthy();
	});
});
