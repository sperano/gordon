// The planning activity panel, end to end on the task page: it shows the
// task's open planning request above the thread, sends cancelPlanning (or,
// once failed, planNow as a retry and startTask) with the real task id and
// a fresh key.
import { act, cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { CommandsApi, Receipt } from './commands';
import type { PlanningActivity } from './planning';
import type { PlanRevision } from './plan';
import TaskPage from './TaskPage.svelte';
import { FakeSource } from './taskstream.fake';
import type { Thread } from './thread';
import { thread } from './thread.fixture';

const receipt = (command: string): Receipt => ({ task: '1', command, duplicate: false });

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

function activity(over: Partial<PlanningActivity> = {}): PlanningActivity {
	return {
		state: 'PLANNING',
		reason: null,
		requestedAt: '2026-12-28T00:00:00Z',
		updatedAt: '2026-12-28T00:01:00Z',
		baseRevision: 0,
		...over
	};
}

function withPlanning(over: Partial<PlanningActivity> = {}): Thread {
	return thread({ planning: activity(over) });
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
		cancelPlanning: vi.fn(async () => receipt('cancel-planning')),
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
		defer: (render: () => void) => render(),
		commands,
		newKey: () => `k${++n}`
	});
	return { commands };
}

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

describe('TaskPage planning', () => {
	afterEach(cleanup);

	it('shows the open planning request above the thread', async () => {
		setup(withPlanning());
		await settle();
		const heading = screen.getByRole('heading', { name: 'Planning' });
		const entries = screen.getByRole('list', { name: 'Thread' });
		expect(heading.compareDocumentPosition(entries) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
	});

	it('cancels planning with the task’s id and a fresh key', async () => {
		const { commands } = setup(withPlanning());
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel planning' }));
		expect(commands.cancelPlanning).toHaveBeenCalledWith('1', 'k1');
	});

	it('shows nothing without a planning request', async () => {
		setup(thread());
		await settle();
		expect(screen.queryByRole('heading', { name: 'Planning' })).toBeNull();
	});

	it('shows nothing once the request was superseded', async () => {
		setup(withPlanning({ state: 'SUPERSEDED', reason: 'approved' }));
		await settle();
		expect(screen.queryByRole('heading', { name: 'Planning' })).toBeNull();
	});

	it('shows the plan panel instead of the Planning box once the plan is ready', async () => {
		setup(thread({ planning: activity({ state: 'PLAN_READY' }), plan: PLAN }));
		await settle();
		expect(screen.queryByRole('heading', { name: 'Planning' })).toBeNull();
		expect(screen.getByRole('heading', { name: 'Plan' })).toBeTruthy();
		expect(screen.getByText(PLAN.title)).toBeTruthy();
	});

	it('retries a failed request with planNow and no text', async () => {
		const { commands } = setup(withPlanning({ state: 'FAILED', reason: 'session-unavailable' }));
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
		expect(commands.planNow).toHaveBeenCalledWith('1', 'k1', null);
	});

	it('starts the task now from a failed request', async () => {
		const { commands } = setup(withPlanning({ state: 'FAILED', reason: 'session-unavailable' }));
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Dispatch' }));
		expect(commands.command).toHaveBeenCalledWith('startTask', '1', 'k1');
	});
});
