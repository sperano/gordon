// The task page's composer by stage (design 3): Note and Chat always,
// plus Revise on a plan proposed and Send to agent on a started task,
// Ctrl+Enter sending Chat and Ctrl+Shift+Enter the primary verb.
import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { DO_HINTS, type CommandsApi, type Receipt } from './commands';
import { CHAT_HINT } from './composer';
import { REVISE_SENT_REASON } from './stageactions';
import type { PlanRevision } from './plan';
import type { PlanningActivity } from './planning';
import TaskPage from './TaskPage.svelte';
import { FakeSource } from './taskstream.fake';
import type { Thread } from './thread';
import { thread } from './thread.fixture';

/** The stored-outcome poll interval the tests drive with fake timers. */
const OUTCOME_POLL_MS = 10;

const receipt = (command: string): Receipt => ({ task: '1', command, duplicate: false });

const PLAN: PlanRevision = {
	revision: 1,
	title: 'Add retry with backoff',
	brief: 'Retry a failed call with exponential backoff.',
	outcome: 'Transient failures recover.',
	scope: 'The client library.',
	exclusions: [],
	acceptanceCriteria: [],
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

function planning(state: PlanningActivity['state'], baseRevision: number): PlanningActivity {
	return { state, reason: null, requestedAt: '2026-12-28T00:00:00Z', updatedAt: '2026-12-28T00:00:00Z', baseRevision };
}

/** A task whose first plan revision answered its request: it waits on the owner. */
function planProposed(over: Partial<Thread> = {}): Thread {
	const base = thread();
	return thread({
		task: { ...base.task, status: 'WAITING_ON_YOU' },
		messageModes: ['ASK', 'NOTE'],
		plan: PLAN,
		planning: planning('PLAN_READY', 0),
		...over
	});
}

function setup(t: Thread, over: Partial<CommandsApi> = {}, props: Record<string, unknown> = {}) {
	const commands: CommandsApi = {
		sendMessage: vi.fn(async () => receipt('message')),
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
		outcome: vi.fn(async () => ({ state: 'waiting' as const })),
		...over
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
		openSource: (url: string) => new FakeSource(url),
		defer: (render: () => void) => render(),
		commands,
		newKey: () => `k${++n}`,
		...props
	});
	return { commands, loadSide };
}

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

const labels = () => within(screen.getByRole('group', { name: 'Send' })).getAllByRole('button').map((b) => b.textContent?.trim());
const hint = () => document.querySelector('.reply .hint')?.textContent?.trim();
const box = () => screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Message' });

async function ctrlEnter(text: string, shiftKey = false) {
	await fireEvent.input(box(), { target: { value: text } });
	await fireEvent.keyDown(box(), { key: 'Enter', ctrlKey: true, shiftKey });
	await settle();
}

/** Ctrl+Shift+Enter: the primary verb. */
async function ctrlShiftEnter(text: string) {
	await ctrlEnter(text, true);
}

describe('TaskPage composer by stage', () => {
	afterEach(cleanup);

	it('offers Revise on a plan proposed, and Ctrl+Shift+Enter asks the Session for the next revision with the text', async () => {
		const { commands, loadSide } = setup(planProposed());
		await settle();
		expect(labels()).toEqual(['Note', 'Chat', 'Revise']);
		expect(hint()).toBe('Revise: the gordon Session drafts v2 from your text.');
		const reads = loadSide.mock.calls.length;
		await ctrlShiftEnter('split it in two');
		expect(commands.planNow).toHaveBeenCalledWith('1', 'k1', 'split it in two');
		expect(commands.sendMessage).not.toHaveBeenCalled();
		expect(within(screen.getByRole('list', { name: 'Messages being sent' })).getByText('revise')).toBeTruthy();
		expect(loadSide.mock.calls.length).toBe(reads + 1);
	});

	it('sends Chat, not Revise, on Ctrl+Enter while Revise is offered on a plan proposed', async () => {
		const { commands } = setup(planProposed());
		await settle();
		expect(labels()).toEqual(['Note', 'Chat', 'Revise']);
		const button = (name: string) => within(screen.getByRole('group', { name: 'Send' })).getByRole('button', { name });
		expect(button('Chat').getAttribute('aria-keyshortcuts')).toBe('Control+Enter Meta+Enter');
		expect(button('Revise').getAttribute('aria-keyshortcuts')).toBe('Control+Shift+Enter Meta+Shift+Enter');
		await ctrlEnter('why two tasks?');
		expect(commands.sendMessage).toHaveBeenCalledWith('1', 'k1', 'ASK', 'why two tasks?');
		expect(commands.planNow).not.toHaveBeenCalled();
		expect(labels()).toEqual(['Note', 'Chat', 'Revise']);
		await ctrlShiftEnter('split it in two');
		expect(commands.planNow).toHaveBeenCalledWith('1', 'k2', 'split it in two');
		expect(commands.sendMessage).toHaveBeenCalledTimes(1);
	});

	it('sends Chat on Ctrl+Enter and Revise on Ctrl+Shift+Enter on a started task with a plan proposed', async () => {
		const { commands } = setup(planProposed({ messageModes: ['ASK', 'DO', 'NOTE'] }));
		await settle();
		expect(labels()).toEqual(['Note', 'Chat', 'Revise']);
		await ctrlEnter('why two tasks?');
		expect(commands.sendMessage).toHaveBeenCalledWith('1', 'k1', 'ASK', 'why two tasks?');
		expect(commands.planNow).not.toHaveBeenCalled();
		await ctrlShiftEnter('split it in two');
		expect(commands.planNow).toHaveBeenCalledWith('1', 'k2', 'split it in two');
		expect(commands.sendMessage).toHaveBeenCalledTimes(1);
	});

	it('offers no second Revise while the first one waits for the worker', async () => {
		const { commands } = setup(planProposed());
		await settle();
		await ctrlShiftEnter('split it in two');
		expect(labels()).toEqual(['Note', 'Chat']);
		expect(hint()).toBe(CHAT_HINT);
		await ctrlEnter('and add a test');
		expect(commands.planNow).toHaveBeenCalledTimes(1);
		expect(commands.sendMessage).toHaveBeenCalledWith('1', 'k2', 'ASK', 'and add a test');
	});

	it('offers Revise again once the Revise sent failed to reach Gordon', async () => {
		setup(planProposed(), { planNow: vi.fn(async () => Promise.reject(new Error('HTTP 503'))) });
		await settle();
		await ctrlShiftEnter('split it in two');
		expect(labels()).toEqual(['Note', 'Chat', 'Revise']);
		expect(hint()).toBe('Revise: the gordon Session drafts v2 from your text.');
	});

	it('offers Revise again once the worker settles the Revise sent as failed', async () => {
		vi.useFakeTimers();
		try {
			const outcome = vi.fn(async () => ({ state: 'failed' as const, reason: 'dead-lettered' }));
			setup(planProposed(), { outcome }, { outcomePollMs: OUTCOME_POLL_MS });
			await vi.advanceTimersByTimeAsync(0);
			await fireEvent.input(box(), { target: { value: 'split it in two' } });
			await fireEvent.keyDown(box(), { key: 'Enter', ctrlKey: true, shiftKey: true });
			await vi.advanceTimersByTimeAsync(0);
			expect(labels()).toEqual(['Note', 'Chat']);
			await vi.advanceTimersByTimeAsync(OUTCOME_POLL_MS);
			expect(outcome).toHaveBeenCalledWith('1', 'k1');
			expect(labels()).toEqual(['Note', 'Chat', 'Revise']);
			expect(hint()).toBe('Revise: the gordon Session drafts v2 from your text.');
		} finally {
			vi.useRealTimers();
		}
	});

	const approveButton = () => screen.getByRole<HTMLButtonElement>('button', { name: 'Approve & run' });
	const keepButton = () => screen.getByRole<HTMLButtonElement>('button', { name: 'Keep for later' });

	it('holds Approve and Keep, saying why, while a Revise sent waits for the worker', async () => {
		setup(planProposed());
		await settle();
		expect(approveButton().disabled).toBe(false);
		await ctrlShiftEnter('split it in two');
		expect(approveButton().disabled).toBe(true);
		expect(keepButton().disabled).toBe(true);
		expect(approveButton().title).toBe(REVISE_SENT_REASON);
		expect(document.querySelector('.stage .reasons')?.textContent).toBe(REVISE_SENT_REASON);
	});

	it('holds Approve and Keep while the Revise sent is still on its way to Gordon', async () => {
		setup(planProposed(), { planNow: vi.fn(() => new Promise<Receipt>(() => {})) });
		await settle();
		await ctrlShiftEnter('split it in two');
		expect(approveButton().disabled).toBe(true);
		expect(keepButton().disabled).toBe(true);
		expect(approveButton().title).toBe(REVISE_SENT_REASON);
	});

	it('gives Approve and Keep back once the Revise sent failed to reach Gordon', async () => {
		setup(planProposed(), { planNow: vi.fn(async () => Promise.reject(new Error('HTTP 503'))) });
		await settle();
		await ctrlShiftEnter('split it in two');
		expect(approveButton().disabled).toBe(false);
		expect(keepButton().disabled).toBe(false);
	});

	it("holds Approve and Keep again for a second Revise once the first one's request moved on", async () => {
		vi.useFakeTimers();
		try {
			const t = planProposed();
			const outcome = vi.fn(async () => ({ state: 'recorded' as const }));
			const { loadSide } = setup(t, { outcome }, { outcomePollMs: OUTCOME_POLL_MS });
			await vi.advanceTimersByTimeAsync(0);
			const { entries, truncated, ...side } = t;
			void entries;
			void truncated;
			const moved = { ...planning('PLAN_READY', 0), updatedAt: '2026-12-28T00:05:00Z' };
			loadSide.mockResolvedValue({ ...side, planning: moved });
			for (const text of ['split it in two', 'and add a test']) {
				await fireEvent.input(box(), { target: { value: text } });
				await fireEvent.keyDown(box(), { key: 'Enter', ctrlKey: true, shiftKey: true });
				await vi.advanceTimersByTimeAsync(0);
				expect(approveButton().disabled).toBe(text === 'and add a test');
				expect(keepButton().disabled).toBe(text === 'and add a test');
				await vi.advanceTimersByTimeAsync(OUTCOME_POLL_MS);
				expect(labels()).toEqual(['Note', 'Chat', 'Revise']);
			}
			expect(outcome).toHaveBeenCalledWith('1', 'k2');
			expect(approveButton().disabled).toBe(true);
			expect(keepButton().disabled).toBe(true);
		} finally {
			vi.useRealTimers();
		}
	});

	it.each<[string, { state: 'recorded' } | { state: 'failed'; reason: string }, boolean]>([
		['holds them once the worker recorded it, the planning request not yet moved on', { state: 'recorded' }, true],
		['gives them back once the worker settles it as failed', { state: 'failed', reason: 'dead-lettered' }, false]
	])('after a Revise, %s', async (_name, settled, held) => {
		vi.useFakeTimers();
		try {
			const outcome = vi.fn(async () => settled);
			setup(planProposed(), { outcome }, { outcomePollMs: OUTCOME_POLL_MS });
			await vi.advanceTimersByTimeAsync(0);
			await fireEvent.input(box(), { target: { value: 'split it in two' } });
			await fireEvent.keyDown(box(), { key: 'Enter', ctrlKey: true, shiftKey: true });
			await vi.advanceTimersByTimeAsync(OUTCOME_POLL_MS);
			expect(outcome).toHaveBeenCalledWith('1', 'k1');
			expect(approveButton().disabled).toBe(held);
			expect(keepButton().disabled).toBe(held);
		} finally {
			vi.useRealTimers();
		}
	});

	it('gives Approve and Keep back once the planning request moves on without revising the plan', async () => {
		const t = planProposed();
		const { loadSide } = setup(t);
		await settle();
		const { entries, truncated, ...side } = t;
		void entries;
		void truncated;
		const moved = { ...planning('PLAN_READY', 0), updatedAt: '2026-12-28T00:05:00Z' };
		// The side read again once the Revise is stored shows the request moved on.
		loadSide.mockResolvedValue({ ...side, planning: moved });
		await ctrlShiftEnter('split it in two');
		expect(loadSide).toHaveBeenLastCalledWith('1');
		expect(approveButton().disabled).toBe(false);
		expect(approveButton().title).toBe('Approve revision 1 of the plan');
	});

	it('offers no Revise while the revision shown is being revised', async () => {
		setup(planProposed({ task: { ...thread().task, status: 'BACKLOG' }, planning: planning('PLANNING', 1) }));
		await settle();
		expect(labels()).toEqual(['Note', 'Chat']);
		expect(hint()).toBe(CHAT_HINT);
	});

	it('offers no Revise once the plan is approved', async () => {
		const approval = {
			revision: 1,
			approvedAt: '2026-12-28T00:00:00Z',
			resolved: [],
			applied: true,
			originalTitle: null,
			originalDescription: null,
			originalDescriptionFormat: null
		};
		setup(planProposed({ task: { ...thread().task, status: 'BACKLOG' }, planApproval: approval, planning: planning('SUPERSEDED', 0) }));
		await settle();
		expect(labels()).toEqual(['Note', 'Chat']);
		expect(hint()).toBe(CHAT_HINT);
	});

	it('offers Send to agent on a started task: Ctrl+Shift+Enter sends a do, Ctrl+Enter a chat', async () => {
		const { commands } = setup(thread());
		await settle();
		expect(labels()).toEqual(['Note', 'Chat', 'Send to agent']);
		expect(hint()).toBe(DO_HINTS.work);
		await ctrlShiftEnter('wrap the call');
		await ctrlEnter('why this?');
		expect(commands.sendMessage).toHaveBeenNthCalledWith(1, '1', 'k1', 'DO', 'wrap the call');
		expect(commands.sendMessage).toHaveBeenNthCalledWith(2, '1', 'k2', 'ASK', 'why this?');
		expect(commands.sendMessage).toHaveBeenCalledTimes(2);
	});

	it('offers no primary verb on a draft, and Ctrl+Enter sends Chat', async () => {
		const { commands } = setup(thread({ task: { ...thread().task, status: 'BACKLOG' }, messageModes: ['ASK', 'NOTE'] }));
		await settle();
		expect(labels()).toEqual(['Note', 'Chat']);
		expect(hint()).toBe(CHAT_HINT);
		await ctrlEnter('why this?');
		expect(commands.sendMessage).toHaveBeenCalledWith('1', 'k1', 'ASK', 'why this?');
		expect(commands.planNow).not.toHaveBeenCalled();
	});
});
