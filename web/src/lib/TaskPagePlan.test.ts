// The plan review panel, end to end on the task page: it shows the
// task's latest plan, sends approvePlan/keepPlan/planNow with the real
// task id and a fresh key, and reads what became of a sent one back from
// the transcript (commandOutcome's fallback, the same the other commands take).
import { act, cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { CommandsApi, Receipt } from './commands';
import TaskPage from './TaskPage.svelte';
import { FakeSource } from './taskstream.fake';
import type { PlanRevision, PlanApproval } from './plan';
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
	createdAt: '2026-12-28T00:00:00Z'
};

function withPlan(over: Partial<Thread> = {}): Thread {
	return thread({ plan: PLAN, ...over });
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
		outcome: vi.fn(async () => ({ state: 'waiting' as const }))
	};
	let n = 0;
	const { entries, truncated, ...side } = t;
	void entries;
	void truncated;
	render(TaskPage, {
		id: '1',
		load: async () => t,
		loadSide: async () => side,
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

describe('TaskPage plan', () => {
	afterEach(cleanup);

	it('shows the task’s latest plan above the thread', async () => {
		setup(withPlan());
		await settle();
		expect(screen.getByText('Add retry with backoff')).toBeTruthy();
		expect(screen.getByText('A failed call is retried up to 3 times.')).toBeTruthy();
		const plan = screen.getByText('Add retry with backoff');
		const entries = screen.getByRole('list', { name: 'Thread' });
		expect(plan.compareDocumentPosition(entries) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
	});

	it('approves the plan with the task’s id and a fresh key', async () => {
		const { commands } = setup(withPlan());
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Approve and start' }));
		expect(commands.approvePlan).toHaveBeenCalledWith('1', 'k1', 1);
	});

	it('keeps the plan for later with the task’s id and a fresh key', async () => {
		const { commands } = setup(withPlan());
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Keep for later' }));
		expect(commands.keepPlan).toHaveBeenCalledWith('1', 'k1', 1);
	});

	it('shows nothing without a plan', async () => {
		setup(thread());
		await settle();
		expect(screen.queryByRole('button', { name: 'Approve and start' })).toBeNull();
	});

	it('shows no action once the revision is already approved', async () => {
		const approval: PlanApproval = {
			revision: 1,
			approvedAt: '2026-12-28T00:00:00Z',
			resolved: [{ agent: 'claude-opus', effort: 'high', cores: null, memory: null }],
			applied: true,
			originalTitle: 'Add retry',
			originalDescription: null,
			originalDescriptionFormat: null
		};
		setup(withPlan({ planApproval: approval }));
		await settle();
		expect(screen.queryByRole('button', { name: 'Approve and start' })).toBeNull();
	});
});
