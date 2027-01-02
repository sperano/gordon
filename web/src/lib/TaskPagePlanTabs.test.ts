// The plan tabs on the task page: which tab opens by default, an older
// revision's read-only tab and the stepper's actions on it, the
// comparison of two revisions, and a newer revision taking the pane.
import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { CommandsApi, Receipt } from './commands';
import type { PlanApproval, PlanRevision } from './plan';
import { planChangedReason } from './stageactions';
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

/** Each tab's label and whether it is selected. */
function tabs() {
	return screen.getAllByRole('tab').map((t) => [t.textContent, t.getAttribute('aria-selected') === 'true']);
}

const approveButton = () => screen.getByRole<HTMLButtonElement>('button', { name: 'Approve & run' });

async function moreItem(name: string) {
	await fireEvent.click(screen.getByRole('button', { name: 'More ▾' }));
	return within(screen.getByRole('menu', { name: 'More' })).getByRole('menuitem', { name });
}

describe('TaskPage plan tabs', () => {
	afterEach(cleanup);

	it('names every revision, newest first, opening the latest while it waits for the owner', async () => {
		setup(planned([V1, V2]));
		await settle();
		expect(tabs()).toEqual([
			['Plan v2', true],
			['Plan v1', false],
			['Thread', false]
		]);
		expect(screen.getByRole('heading', { name: 'Add retry with backoff' })).toBeTruthy();
		expect(screen.getByRole('button', { name: 'Approve and dispatch' })).toBeTruthy();
	});

	it('opens the thread once the latest revision is approved', async () => {
		setup(
			planned([V1, V2], {
				task: { ...thread().task, status: 'QUEUED' },
				planning: null,
				planApproval: APPROVAL
			})
		);
		await settle();
		expect(tabs().find((t) => t[1])).toEqual(['Thread', true]);
		expect(screen.getByRole('list', { name: 'Thread' })).toBeTruthy();
	});

	it('opens the thread, with no tabs, for a task without a plan', async () => {
		setup(thread());
		await settle();
		expect(screen.queryAllByRole('tab')).toEqual([]);
		expect(screen.getByRole('list', { name: 'Thread' })).toBeTruthy();
	});

	it('reads an older revision without its decision, and the stepper says why it cannot approve it', async () => {
		const { commands } = setup(planned([V1, V2]));
		await settle();
		await fireEvent.click(screen.getByRole('tab', { name: 'Plan v1' }));
		expect(screen.getByRole('note').textContent?.trim()).toBe('Revision 1, replaced by v2.');
		expect(
			within(screen.getByRole('tabpanel')).getByRole('heading', {
				name: 'Add retry'
			})
		).toBeTruthy();
		expect(screen.getByText('Jitter or not?')).toBeTruthy();
		expect(screen.getByText('One task: the task itself runs the plan.')).toBeTruthy();
		expect(screen.queryByRole('button', { name: 'Approve and dispatch' })).toBeNull();
		expect(screen.queryByRole('button', { name: '✎ change before approving' })).toBeNull();
		expect(approveButton().disabled).toBe(true);
		expect(approveButton().title).toBe(planChangedReason(2));
		expect(screen.getByText(planChangedReason(2))).toBeTruthy();
		await fireEvent.click(screen.getByRole('tab', { name: 'Plan v2' }));
		expect(approveButton().disabled).toBe(false);
		await fireEvent.click(approveButton());
		await settle();
		expect(commands.approvePlan).toHaveBeenCalledWith('1', 'k1', 2, {
			agent: null,
			effort: null,
			cores: null,
			memory: null
		});
	});

	it('keeps the plan tab once the revision approved from it is delivered', async () => {
		const { commands, emit, loadSide, side } = setup(planned([V1, V2]));
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Approve and dispatch' }));
		await settle();
		expect(commands.approvePlan).toHaveBeenCalledWith('1', 'k1', 2, {
			agent: null,
			effort: null,
			cores: null,
			memory: null
		});
		loadSide.mockResolvedValueOnce({
			...side,
			task: { ...side.task, status: 'QUEUED' },
			planning: null,
			planApproval: APPROVAL
		});
		await emit('plan', {
			latest: 2,
			approved: 2,
			applied: true,
			planningState: null,
			planningAt: null
		});
		await settle();
		expect(loadSide).toHaveBeenCalled();
		expect(screen.queryByRole('button', { name: 'Approve and dispatch' })).toBeNull();
		expect(tabs().find((t) => t[1])).toEqual(['Plan v2', true]);
	});

	it('says an older revision was the approved one', async () => {
		setup(planned([V1, V2], { planApproval: { ...APPROVAL, revision: 1 } }));
		await settle();
		await fireEvent.click(screen.getByRole('tab', { name: 'Plan v1' }));
		expect(screen.getByRole('note').textContent?.trim()).toBe('Revision 1, approved.');
	});

	it('acts on the latest revision under the thread tab', async () => {
		const { commands } = setup(planned([V1, V2]));
		await settle();
		await fireEvent.click(screen.getByRole('tab', { name: 'Thread' }));
		expect(screen.queryByRole('heading', { name: 'Add retry with backoff' })).toBeNull();
		await fireEvent.click(approveButton());
		await settle();
		expect(commands.approvePlan).toHaveBeenCalledWith('1', 'k1', 2, {
			agent: null,
			effort: null,
			cores: null,
			memory: null
		});
	});

	it('compares the revision shown with the one before it, from the stepper, until closed', async () => {
		setup(planned([V1, V2]));
		await settle();
		await fireEvent.click(await moreItem('Compare v1 ↔ v2'));
		const table = screen.getByRole('table');
		const rows = within(table)
			.getAllByRole('row')
			.map((r) => r.querySelector('th')?.textContent);
		expect(rows).toEqual(['Field', 'Title', 'Outcome', 'Scope', 'Brief', 'Acceptance', 'Open questions', 'Shape', 'Runs with']);
		expect(screen.getByText('3 fields changed')).toBeTruthy();
		const acceptance = within(table).getByRole('row', { name: /^Acceptance/ });
		expect(
			within(acceptance)
				.getAllByRole('cell')
				.map((c) => c.textContent?.trim())
		).toEqual(['removed: A failed call is retried up to 3 times.', 'added: A failed call is retried up to 5 times.']);
		expect(tabs().find((t) => t[1])).toEqual(['Plan v2', true]);
		await fireEvent.click(screen.getByRole('button', { name: 'Close comparison' }));
		expect(screen.queryByRole('table')).toBeNull();
		expect(screen.getByRole('button', { name: 'Approve and dispatch' })).toBeTruthy();
	});

	it('offers no comparison for the first revision shown', async () => {
		setup(planned([V1, V2]));
		await settle();
		await fireEvent.click(screen.getByRole('tab', { name: 'Plan v1' }));
		const item = await moreItem('Compare revisions');
		expect(item.getAttribute('aria-disabled') ?? (item as HTMLButtonElement).disabled.toString()).toBe('true');
	});

	it('keeps the tab the owner chose while the latest stays, and opens a newer revision once it comes', async () => {
		const { emit, loadSide, side } = setup(planned([V1]));
		await settle();
		await fireEvent.click(screen.getByRole('tab', { name: 'Thread' }));
		loadSide.mockResolvedValueOnce({ ...side });
		await emit('plan', {
			latest: 1,
			approved: 0,
			applied: false,
			planningState: 'plan_ready',
			planningAt: null
		});
		await settle();
		expect(tabs().find((t) => t[1])).toEqual(['Thread', true]);
		loadSide.mockResolvedValueOnce({
			...side,
			plan: V2,
			planRevisions: [V1, V2]
		});
		await emit('plan', {
			latest: 2,
			approved: 0,
			applied: false,
			planningState: 'plan_ready',
			planningAt: null
		});
		await settle();
		expect(tabs()).toEqual([
			['Plan v2', true],
			['Plan v1', false],
			['Thread', false]
		]);
	});
});
