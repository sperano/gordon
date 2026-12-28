// The description's editor on the task page: "Add a description" and
// "Edit description" offered on an idle task never planned, gone once a
// plan was asked for or the work started, the description then read-only.
import { act, cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { DescriptionsApi } from './description';
import type { PlanRevision } from './plan';
import type { PlanningActivity } from './planning';
import TaskPage from './TaskPage.svelte';
import { FakeSource } from './taskstream.fake';
import type { TaskStatus, Thread } from './thread';
import { thread } from './thread.fixture';

const PLANNING: PlanningActivity = {
	state: 'PLANNING',
	reason: null,
	requestedAt: '2026-12-28T00:00:00Z',
	updatedAt: '2026-12-28T00:01:00Z'
};

const PLAN: PlanRevision = {
	revision: 1,
	title: 'Add retry with backoff',
	brief: 'Retry a failed call with exponential backoff.',
	outcome: 'Transient failures recover without owner intervention.',
	scope: 'The client library.',
	exclusions: [],
	acceptanceCriteria: ['A failed call is retried up to 3 times.'],
	assumptions: [],
	openQuestions: [],
	shape: 'TASK',
	task: { agent: null, effort: null, cores: null, memory: null },
	rationale: null,
	children: [],
	author: 'session',
	createdAt: '2026-12-28T00:00:00Z',
	keptAt: null
};

function withStatus(status: TaskStatus, over: Partial<Thread> = {}): Thread {
	const t = thread({ description: null, ...over });
	return { ...t, task: { ...t.task, status } };
}

async function show(t: Thread) {
	const descriptions: DescriptionsApi = { edit: vi.fn() };
	const sources: FakeSource[] = [];
	const { entries, truncated, ...side } = t;
	void entries;
	void truncated;
	// What the server holds: a status change makes the page read it again.
	let task = t.task;
	render(TaskPage, {
		id: '1',
		load: async () => t,
		loadSide: async () => ({ ...side, task }),
		loadEvents: async () => ({ events: [], next: null }),
		openSource: (url: string) => {
			const s = new FakeSource(url);
			sources.push(s);
			return s;
		},
		defer: (render: () => void) => render(),
		descriptions
	});
	await act(() => new Promise((r) => setTimeout(r, 0)));
	/** Pushes the task's new state down the page's live stream. */
	const pushTask = (next: Thread['task']) => {
		task = next;
		return act(() => sources[sources.length - 1].emit('task', next));
	};
	return { descriptions, pushTask };
}

const add = () => screen.queryByRole('button', { name: 'Add a description' });
const edit = () => screen.queryByRole('button', { name: 'Edit description' });
const MD = { description: 'Do it', descriptionFormat: 'MARKDOWN' as const };

describe('TaskPage description', () => {
	afterEach(cleanup);

	it('offers to add a description to an idle task never planned', async () => {
		await show(withStatus('BACKLOG'));
		expect(add()).not.toBeNull();
	});

	it('offers no add once planning was asked for', async () => {
		await show(withStatus('BACKLOG', { planning: PLANNING }));
		expect(add()).toBeNull();
	});

	it('offers no add once a plan was written', async () => {
		await show(withStatus('BACKLOG', { plan: PLAN }));
		expect(add()).toBeNull();
	});

	it.each<TaskStatus>(['QUEUED', 'RUNNING', 'WAITING_ON_YOU', 'REVIEW', 'READY_TO_MERGE', 'DONE', 'WONT_DO'])(
		'offers no add on a task out of the backlog (%s)',
		async (status) => {
			await show(withStatus(status));
			expect(add()).toBeNull();
			expect(screen.queryByRole('region', { name: 'Description' })).toBeNull();
		}
	);

	it('offers to edit an existing description of an idle task never planned', async () => {
		await show(withStatus('BACKLOG', MD));
		expect(edit()).not.toBeNull();
	});

	it('offers no edit once planning was asked for', async () => {
		await show(withStatus('BACKLOG', { ...MD, planning: PLANNING }));
		expect(screen.getByRole('region', { name: 'Description' }).textContent).toContain('Do it');
		expect(edit()).toBeNull();
	});

	it('offers no edit once a plan was written', async () => {
		await show(withStatus('BACKLOG', { ...MD, plan: PLAN }));
		expect(edit()).toBeNull();
	});

	it.each<TaskStatus>(['QUEUED', 'RUNNING', 'WAITING_ON_YOU', 'REVIEW', 'READY_TO_MERGE', 'DONE', 'WONT_DO'])(
		'shows the description read-only on a task out of the backlog (%s)',
		async (status) => {
			await show(withStatus(status, MD));
			expect(screen.getByRole('region', { name: 'Description' }).textContent).toContain('Do it');
			expect(edit()).toBeNull();
		}
	);

	it('says the task is archived when it was archived while the editor was open', async () => {
		const t = withStatus('BACKLOG', MD);
		const { descriptions, pushTask } = await show(t);
		await fireEvent.click(edit()!);
		await pushTask({ ...t.task, archived: true });
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		expect(descriptions.edit).not.toHaveBeenCalled();
		expect(screen.getByRole('alert').textContent).toBe('Not saved: the task is archived, so its description is read-only.');
	});

	it('says the task is locked when it started while the editor was open', async () => {
		const t = withStatus('BACKLOG', MD);
		const { descriptions, pushTask } = await show(t);
		await fireEvent.click(edit()!);
		await pushTask({ ...t.task, status: 'RUNNING' });
		await act(() => new Promise((r) => setTimeout(r, 0)));
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		expect(descriptions.edit).not.toHaveBeenCalled();
		expect(screen.getByRole('alert').textContent).toBe('Not saved: the task is planned or started, so its description is locked.');
	});
});
