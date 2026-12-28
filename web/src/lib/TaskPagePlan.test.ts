// The plan review panel, end to end on the task page: it shows the
// task's latest plan, sends approvePlan/keepPlan/planNow with the real
// task id and a fresh key, and reads what became of a sent one back from
// the transcript (commandOutcome's fallback, the same the other commands take).
import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { CommandsApi, Outcome, Receipt } from './commands';
import { fakeApi } from './newtask.fixture';
import type { NewTaskApi } from './newtask';
import TaskPage from './TaskPage.svelte';
import { FakeSource } from './taskstream.fake';
import type { PlanRevision, PlanApproval } from './plan';
import type { Thread } from './thread';
import { entry, stream, thread } from './thread.fixture';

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

/** The plan panel's poll, short enough to step through with fake timers. */
const POLL_MS = 1_000;
/** PlanPanel's default poll limit, after which an unanswered command reads unknown. */
const PLAN_POLL_LIMIT_MS = 5 * 60_000;

function setup(t: Thread, tasks?: NewTaskApi, relationPollMs?: number) {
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
		defer: (render: () => void) => render(),
		commands,
		tasks,
		newKey: () => `k${++n}`,
		...(relationPollMs === undefined ? {} : { relationPollMs })
	});
	const emit = (type: string, value: unknown) => act(() => sources[sources.length - 1].emit(type, value));
	return { commands, emit, loadSide };
}

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

/** settle, under fake timers. */
async function settleFake() {
	await act(() => vi.advanceTimersByTimeAsync(0));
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

	it('renders the applied plan’s original idea by its recorded format, not the task’s current one', async () => {
		const approval: PlanApproval = {
			revision: 1,
			approvedAt: '2026-12-28T00:00:00Z',
			resolved: [{ agent: 'claude-opus', effort: 'high', cores: null, memory: null }],
			applied: true,
			originalTitle: 'Add retry',
			originalDescription: '<p>too much text</p>',
			originalDescriptionFormat: 'HTML'
		};
		setup(withPlan({ planApproval: approval, descriptionFormat: 'MARKDOWN' }));
		await settle();
		const plan = within(screen.getByRole('region', { name: 'Plan' }));
		expect(plan.getByText('too much text').tagName).toBe('P');
		expect(plan.queryByText(/<p>/)).toBeNull();
	});

	it('renders the pending plan’s original idea by the task’s current format', async () => {
		setup(
			withPlan({
				description: 'Let’s use **bold** text.',
				descriptionFormat: 'MARKDOWN'
			})
		);
		await settle();
		const plan = within(screen.getByRole('region', { name: 'Plan' }));
		expect(plan.getByText('bold').tagName).toBe('STRONG');
	});

	it('renders the pending plan’s original idea as HTML when the task’s current format is HTML', async () => {
		setup(
			withPlan({
				description: '<p>too much text</p>',
				descriptionFormat: 'HTML'
			})
		);
		await settle();
		const plan = within(screen.getByRole('region', { name: 'Plan' }));
		expect(plan.getByText('too much text').tagName).toBe('P');
		expect(plan.queryByText(/<p>/)).toBeNull();
	});

	it('shows the original idea’s attached image by its reference', async () => {
		setup(
			withPlan({
				description: 'See the screenshot.\n\n![shot](/api/uploads/9)',
				descriptionFormat: 'MARKDOWN',
				attachments: [
					{
						id: '3',
						fileName: 'shot.png',
						contentType: 'image/png',
						size: 2048,
						createdAt: '2026-12-01T10:00:00Z',
						author: 'eric',
						url: '/api/attachments/3',
						missing: null,
						uploadId: '9'
					}
				]
			})
		);
		await settle();
		const plan = within(screen.getByRole('region', { name: 'Plan' }));
		expect(plan.getByRole('img', { name: 'shot' }).getAttribute('src')).toBe('/api/attachments/3');
	});

	it('loads the plan’s project options once, not again on every later refresh once the load fails', async () => {
		const { api } = fakeApi();
		api.options.mockRejectedValueOnce(new Error('boom'));
		const { emit, loadSide } = setup(withPlan(), api);
		await settle();
		expect(api.options).toHaveBeenCalledTimes(1);
		// Each new side-kind entry makes the page re-read its surroundings, replacing page.side
		// (and its plan) with a fresh object of the same content; none of these should retry options().
		await emit('entry', entry(10, { kind: 'run_event' }));
		await settle();
		await emit('entry', entry(11, { kind: 'run_event' }));
		await settle();
		expect(loadSide).toHaveBeenCalledTimes(2);
		expect(api.options).toHaveBeenCalledTimes(1);
	});

	it('shows a later revision the stream announces, the task’s status unchanged', async () => {
		const t = withPlan();
		const { emit, loadSide } = setup(t);
		await settle();
		const { entries, truncated, ...side } = t;
		void entries;
		void truncated;
		loadSide.mockResolvedValueOnce({ ...side, plan: { ...PLAN, revision: 2, title: 'Add retry with jitter' } });
		await emit('plan', { latest: 2, approved: 0, applied: false, planningState: 'plan_ready', planningAt: null });
		await settle();
		expect(loadSide).toHaveBeenCalledTimes(1);
		expect(screen.getByText('Add retry with jitter')).toBeTruthy();
		expect(screen.queryByText('Add retry with backoff')).toBeNull();
	});

	it('retries a failed options load once the task moves to another project', async () => {
		const { api } = fakeApi();
		api.options.mockRejectedValueOnce(new Error('boom'));
		const plan = withPlan();
		const { emit } = setup(plan, api);
		await settle();
		expect(api.options).toHaveBeenCalledTimes(1);
		await emit('task', { ...plan.task, project: 'other' });
		await settle();
		expect(api.options).toHaveBeenCalledTimes(2);
	});
});

describe('TaskPage plan, approve and start', () => {
	afterEach(cleanup);

	const runItem = (uid: string) => screen.getByRole('region', { name: `Run ${uid}` }).closest('li');

	/** Approves and starts, lets the panel poll for waitMs, runs check, then shows a new run, all under fake timers. */
	async function approveUnderFakeTimers(waitMs: number, emit: (type: string, value: unknown) => Promise<void>, check: () => void = () => {}) {
		vi.useFakeTimers();
		try {
			await settleFake();
			await fireEvent.click(screen.getByRole('button', { name: 'Approve and start' }));
			await settleFake();
			await act(() => vi.advanceTimersByTimeAsync(waitMs));
			check();
			await emit('run', stream('bb', { runName: 'run-b' }));
			await settleFake();
		} finally {
			vi.useRealTimers();
		}
	}

	async function scrolls(run: () => Promise<void>): Promise<Element[]> {
		const scroll = vi.spyOn(Element.prototype, 'scrollIntoView');
		try {
			await run();
			for (const args of scroll.mock.calls) {
				expect(args).toEqual([{ block: 'start' }]);
			}
			return scroll.mock.contexts as Element[];
		} finally {
			scroll.mockRestore();
		}
	}

	it('scrolls to the run the approval started, once, past the runs already shown', async () => {
		const scrolled = await scrolls(async () => {
			const { emit } = setup(withPlan());
			await settle();
			await emit('run', stream('aa', { runName: 'run-a' }));
			await fireEvent.click(screen.getByRole('button', { name: 'Approve and start' }));
			await settle();
			await emit('run', stream('bb', { runName: 'run-b', createdAt: '2026-12-06T12:02:00Z' }));
			await settle();
			await emit('run', stream('cc', { runName: 'run-c', createdAt: '2026-12-06T12:03:00Z' }));
			await settle();
		});
		expect(scrolled).toEqual([runItem('run-b')]);
	});

	it('leaves the page where it is when a run starts without an approval', async () => {
		const scrolled = await scrolls(async () => {
			const { emit } = setup(withPlan());
			await settle();
			await emit('run', stream('bb', { runName: 'run-b' }));
			await settle();
		});
		expect(screen.getByRole('region', { name: 'Run run-b' })).toBeTruthy();
		expect(scrolled).toEqual([]);
	});

	it('does not follow a run when approving a subtasks plan', async () => {
		const scrolled = await scrolls(async () => {
			const { emit } = setup(withPlan({ plan: { ...PLAN, shape: 'CHILDREN' } }));
			await settle();
			await fireEvent.click(screen.getByRole('button', { name: 'Approve plan and start' }));
			await settle();
			await emit('run', stream('bb', { runName: 'run-b' }));
			await settle();
		});
		expect(screen.getByRole('region', { name: 'Run run-b' })).toBeTruthy();
		expect(scrolled).toEqual([]);
	});

	it('does not follow a run when the approval could not be sent', async () => {
		const scrolled = await scrolls(async () => {
			const { commands, emit } = setup(withPlan());
			vi.mocked(commands.approvePlan).mockRejectedValueOnce(new Error('offline'));
			await settle();
			await fireEvent.click(screen.getByRole('button', { name: 'Approve and start' }));
			await settle();
			expect(screen.getByRole('alert').textContent).toBe('Could not send the plan command: offline');
			await emit('run', stream('bb', { runName: 'run-b' }));
			await settle();
		});
		expect(screen.getByRole('region', { name: 'Run run-b' })).toBeTruthy();
		expect(scrolled).toEqual([]);
	});

	it.each<[string, Outcome]>([
		['refused', { state: 'refused', unchanged: false, reason: 'plan-changed' }],
		['failed', { state: 'failed', reason: 'boom' }]
	])('stops following once Gordon %s the approval', async (_name, o) => {
		const scrolled = await scrolls(async () => {
			const { commands, emit } = setup(withPlan(), undefined, POLL_MS);
			vi.mocked(commands.outcome).mockResolvedValue(o);
			await approveUnderFakeTimers(POLL_MS, emit);
		});
		expect(screen.getByRole('region', { name: 'Run run-b' })).toBeTruthy();
		expect(scrolled).toEqual([]);
	});

	it('stops following once Gordon never says what became of the approval', async () => {
		const scrolled = await scrolls(async () => {
			const { emit } = setup(withPlan(), undefined, POLL_MS);
			await approveUnderFakeTimers(PLAN_POLL_LIMIT_MS, emit, () => {
				expect(screen.getByText('Sent, but Gordon has not said what became of it: look at the task.')).toBeTruthy();
			});
		});
		expect(screen.getByRole('region', { name: 'Run run-b' })).toBeTruthy();
		expect(scrolled).toEqual([]);
	});

	it('keeps following once Gordon recorded the approval', async () => {
		const scrolled = await scrolls(async () => {
			const { commands, emit } = setup(withPlan(), undefined, POLL_MS);
			vi.mocked(commands.outcome).mockResolvedValue({ state: 'recorded' });
			await approveUnderFakeTimers(POLL_MS, emit);
		});
		expect(scrolled).toEqual([runItem('run-b')]);
	});
});
