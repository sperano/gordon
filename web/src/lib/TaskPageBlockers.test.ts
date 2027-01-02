// The task page's stage stepper as the task's blockers make it: the Run
// step of a queued task names the open blocker it waits for (the lowest
// open id of relations.blockedBy), and a startable task an open task
// blocks (task.openBlockers) offers Start when unblocked.
import { act, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import type { CommandsApi, Receipt } from './commands';
import TaskPage from './TaskPage.svelte';
import { FakeSource } from './taskstream.fake';
import type { RelatedTask, TaskStatus, Thread } from './thread';
import { thread } from './thread.fixture';

const receipt = (command: string): Receipt => ({ task: '1', command, duplicate: false });

function setup(t: Thread) {
	const commands = { command: vi.fn(async (c: string) => receipt(c)) } as unknown as CommandsApi;
	const { entries, truncated, ...side } = t;
	void entries;
	void truncated;
	render(TaskPage, {
		id: '1',
		load: async () => t,
		loadSide: async () => side,
		loadEvents: async () => ({ events: [], next: null }),
		openSource: (url: string) => new FakeSource(url),
		defer: (r: () => void) => r(),
		commands
	});
}

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

const blocker = (id: string, title: string, status: TaskStatus): RelatedTask => ({ id, project: 'gordon', title, status });

/** A task of status with blockedBy, openBlockers counting its open ones. */
function blocked(status: TaskStatus, blockedBy: RelatedTask[], openBlockers: number): Thread {
	const t = thread();
	return {
		...t,
		task: { ...t.task, status, openBlockers },
		relations: { ...t.relations, blockedBy, blocking: [blocker('9', 'Not a blocker', 'BACKLOG')] }
	};
}

describe('TaskPage blockers', () => {
	it("names a queued task's open blocker in its Run step, not the done one or a task it blocks", async () => {
		setup(blocked('QUEUED', [blocker('3', 'Done first', 'DONE'), blocker('5', 'Land the schema', 'RUNNING')], 1));
		await settle();
		expect(screen.getByText('· starts when Land the schema is done')).toBeTruthy();
		expect(screen.queryByText('· queued')).toBeNull();
	});

	it('offers a backlog task an open task blocks Start when unblocked instead of Skip to Run', async () => {
		setup(blocked('BACKLOG', [blocker('5', 'Land the schema', 'RUNNING')], 1));
		await settle();
		expect(screen.getByRole('button', { name: 'Start when unblocked ▸' })).toBeTruthy();
		expect(screen.queryByRole('button', { name: 'Skip to Run ▸' })).toBeNull();
	});

	it('offers a backlog task whose blockers are done Skip to Run', async () => {
		setup(blocked('BACKLOG', [blocker('3', 'Done first', 'DONE')], 0));
		await settle();
		expect(screen.getByRole('button', { name: 'Skip to Run ▸' })).toBeTruthy();
		expect(screen.queryByRole('button', { name: 'Start when unblocked ▸' })).toBeNull();
	});
});
