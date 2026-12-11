// The task page's go or no-go: a decision reads the page's surroundings
// again, and the banner or panel goes once the proposals are decided.
import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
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

function setup(before: Thread, after: Thread) {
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
		newKey: () => 'k1'
	});
	return { decide, loadSide };
}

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
		await fireEvent.click(screen.getByRole('button', { name: 'Approve' }));
		await wait();
		expect(decide).toHaveBeenCalledExactlyOnceWith('approve', '3', 'k1', ['8']);
		expect(loadSide).toHaveBeenCalledWith('1');
		expect(screen.queryByRole('region', { name: 'Waiting for your go' })).toBeNull();
		expect(screen.getByRole('status').textContent).toBe('Go for 1 proposal sent.');
	});

	it("hides a parent's panel once no proposal waits", async () => {
		const { decide } = setup(thread({ agentSubtasks: WAITING }), thread());
		await wait();
		expect(screen.getByRole('region', { name: 'Agent subtasks' })).toBeTruthy();
		await fireEvent.click(screen.getByRole('button', { name: 'Reject' }));
		await wait();
		expect(decide).toHaveBeenCalledExactlyOnceWith('reject', '1', 'k1', ['1']);
		expect(screen.queryByRole('region', { name: 'Agent subtasks' })).toBeNull();
		expect(screen.getByRole('status').textContent).toBe('No-go for 1 proposal sent.');
	});
});
