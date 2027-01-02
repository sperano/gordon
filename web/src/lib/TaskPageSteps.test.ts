// The stage stepper's reached Draft and Plan steps on the task page:
// each opens what it produced to read, the draft (the task as written
// before its plan) or the plan's approved revision, without its decision.
import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { CommandsApi, Receipt } from './commands';
import type { PlanApproval, PlanRevision } from './plan';
import TaskPage from './TaskPage.svelte';
import { FakeSource } from './taskstream.fake';
import type { Thread } from './thread';
import { thread } from './thread.fixture';

const receipt = (command: string): Receipt => ({
	task: '1',
	command,
	duplicate: false
});

const V1: PlanRevision = {
	revision: 1,
	title: 'Add retry',
	brief: 'Retry a failed call.',
	outcome: 'Transient failures recover.',
	scope: 'The client library.',
	exclusions: [],
	acceptanceCriteria: ['A failed call is retried up to 3 times.'],
	assumptions: [],
	openQuestions: ['Jitter or not?'],
	shape: 'TASK',
	task: { agent: null, effort: null, cores: null, memory: null },
	rationale: null,
	children: [],
	author: 'session',
	createdAt: '2026-12-28T00:00:00Z',
	keptAt: null
};

const V2: PlanRevision = {
	...V1,
	revision: 2,
	title: 'Add retry with backoff',
	acceptanceCriteria: ['A failed call is retried up to 5 times.'],
	openQuestions: []
};

const AT = '2026-12-28T00:00:00Z';
const READY = {
	state: 'PLAN_READY' as const,
	reason: null,
	requestedAt: AT,
	updatedAt: AT,
	baseRevision: 1
};

const APPROVAL: PlanApproval = {
	revision: 2,
	approvedAt: AT,
	resolved: [],
	applied: true,
	originalTitle: null,
	originalDescription: null,
	originalDescriptionFormat: null
};

/** A task waiting on the owner with revisions (the latest last) proposed. */
function planned(revisions: PlanRevision[], over: Partial<Thread> = {}): Thread {
	return thread({
		task: { ...thread().task, status: 'WAITING_ON_YOU' },
		runs: [],
		planning: READY,
		plan: revisions[revisions.length - 1],
		planRevisions: revisions,
		...over
	});
}

function setup(t: Thread) {
	const sources: FakeSource[] = [];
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
		cancelPlanning: vi.fn(),
		outcome: vi.fn(async () => ({ state: 'waiting' as const }))
	};
	let n = 0;
	const { entries, truncated, ...side } = t;
	void entries;
	void truncated;
	const loadSide = vi.fn(async () => side);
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
		defer: (r: () => void) => r(),
		commands,
		newKey: () => `k${++n}`
	});
	const emit = (type: string, value: unknown) => act(() => sources[sources.length - 1].emit(type, value));
	return { commands, emit, loadSide, side };
}

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

const stages = () => screen.getByRole('list', { name: 'Stages' });

/** A running task whose revision 2 was approved and applied over its draft. */
function running(): Thread {
	return planned([V1, V2], {
		task: { ...thread().task, title: 'Add retry with backoff', status: 'RUNNING' },
		planning: null,
		description: 'Retry a failed call.',
		descriptionFormat: 'MARKDOWN',
		planApproval: {
			...APPROVAL,
			originalTitle: 'retry please',
			originalDescription: 'calls **fail** at night',
			originalDescriptionFormat: 'MARKDOWN'
		}
	});
}

describe('TaskPage stepper steps', () => {
	afterEach(cleanup);

	it('opens the approved revision from Plan, read only', async () => {
		setup(running());
		await settle();
		expect(screen.getByRole('list', { name: 'Thread' })).toBeTruthy();
		await fireEvent.click(within(stages()).getByRole('button', { name: 'Plan · v2 ✓' }));
		expect(screen.getByRole('tab', { name: 'Plan v2' }).getAttribute('aria-selected')).toBe('true');
		expect(within(screen.getByRole('tabpanel')).getByRole('heading', { name: 'Add retry with backoff' })).toBeTruthy();
		expect(screen.queryByRole('button', { name: 'Approve and dispatch' })).toBeNull();
		expect(screen.queryByRole('button', { name: '✎ change before approving' })).toBeNull();
	});

	it('opens the draft the plan replaced from Draft, and goes back to the thread', async () => {
		setup(running());
		await settle();
		await fireEvent.click(within(stages()).getByRole('button', { name: 'Draft' }));
		const draft = screen.getByRole('region', { name: 'Draft' });
		expect(within(draft).getByRole('note').textContent?.trim()).toBe(
			'Read only: the task as written, before plan v2 replaced it.'
		);
		expect(within(draft).getByRole('heading', { name: 'retry please' })).toBeTruthy();
		expect(within(draft).getByText('fail').tagName).toBe('STRONG');
		expect(within(draft).queryByRole('button', { name: 'Edit description' })).toBeNull();
		expect(screen.getAllByRole('tab').filter((t) => t.getAttribute('aria-selected') === 'true')).toEqual([]);
		expect(screen.queryByRole('tabpanel')).toBeNull();
		expect(screen.queryByRole('list', { name: 'Thread' })).toBeNull();
		await fireEvent.click(within(draft).getByRole('button', { name: 'Back to thread' }));
		expect(screen.queryByRole('region', { name: 'Draft' })).toBeNull();
		expect(screen.getByRole('tab', { name: 'Thread' }).getAttribute('aria-selected')).toBe('true');
	});

	it("opens the task's own title and description from Draft when no plan replaced them", async () => {
		setup(
			thread({
				task: { ...thread().task, status: 'RUNNING' },
				description: 'Calls fail.',
				descriptionFormat: 'MARKDOWN'
			})
		);
		await settle();
		expect(within(stages()).getAllByRole('button').map((b) => b.textContent?.trim())).toEqual(['Draft']);
		await fireEvent.click(within(stages()).getByRole('button', { name: 'Draft' }));
		const draft = screen.getByRole('region', { name: 'Draft' });
		expect(within(draft).getByRole('note').textContent?.trim()).toBe('Read only: the task as written.');
		expect(within(draft).getByRole('heading', { name: 'Add retry' })).toBeTruthy();
		expect(within(draft).getByText('Calls fail.')).toBeTruthy();
	});

	it('says a draft without a description has none', async () => {
		setup(thread({ task: { ...thread().task, status: 'RUNNING' } }));
		await settle();
		await fireEvent.click(within(stages()).getByRole('button', { name: 'Draft' }));
		expect(within(screen.getByRole('region', { name: 'Draft' })).getByText('No description.')).toBeTruthy();
	});

	it('says a draft whose description is only whitespace has none', async () => {
		setup(
			thread({
				task: { ...thread().task, status: 'RUNNING' },
				description: '   ',
				descriptionFormat: 'MARKDOWN'
			})
		);
		await settle();
		await fireEvent.click(within(stages()).getByRole('button', { name: 'Draft' }));
		const draft = screen.getByRole('region', { name: 'Draft' });
		expect(within(draft).getByText('No description.')).toBeTruthy();
		expect(draft.querySelector('.body')).toBeNull();
	});
});
