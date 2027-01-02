// The thread page's commands and messages the transcript holds nothing
// of: their stored row says what became of them (a dead letter, a task no
// configured project holds), so the page stops saying "waiting". And what
// a do says it does, by the task's status.
import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { commandKey, DO_HINTS, UNKNOWN_OUTCOME_TEXT, type CommandsApi, type Outcome, type Receipt } from './commands';
import { CREATED_NOTICE_MS } from './newtaskoutcome';
import { COMMAND_PROBLEM_MS, STORED_OUTCOME_POLL_LIMIT_MS } from './outbox.svelte';
import TaskPage from './TaskPage.svelte';
import { FakeSource } from './taskstream.fake';
import type { Thread } from './thread';
import { entry, thread } from './thread.fixture';

const POLL_MS = 5;

const receipt = (command: string): Receipt => ({ task: '1', command, duplicate: false });

/** What the page reads around the thread: the task as it stands, unless loadSide says otherwise. */
type LoadSide = (side: Omit<Thread, 'entries' | 'truncated'>) => Promise<Omit<Thread, 'entries' | 'truncated'>>;

function setup(t: Thread, outcomes: Record<string, Outcome>, loadSide: LoadSide = async (side) => side) {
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
		outcome: vi.fn(async (_id: string, key: string) => outcomes[key] ?? { state: 'waiting' })
	};
	let n = 0;
	const { entries, truncated, ...side } = t;
	void entries;
	void truncated;
	render(TaskPage, {
		id: '1',
		load: async () => t,
		loadSide: () => loadSide(side),
		loadEvents: async () => ({ events: [], next: null }),
		openSource: (url: string) => {
			const s = new FakeSource(url);
			sources.push(s);
			return s;
		},
		defer: (render: () => void) => render(),
		commands,
		newKey: () => `k${++n}`,
		outcomePollMs: POLL_MS
	});
	const emit = (type: string, value: unknown) => act(() => sources[sources.length - 1].emit(type, value));
	return { commands, emit };
}

async function wait(ms = 0) {
	await act(() => new Promise((r) => setTimeout(r, ms)));
}

describe('TaskPage stored outcomes', () => {
	afterEach(() => {
		vi.useRealTimers();
	});

	/** Chooses Auto merge from the stage's More menu. */
	async function chooseAutoMerge() {
		await fireEvent.click(screen.getByRole('button', { name: 'More ▾' }));
		await fireEvent.click(within(screen.getByRole('menu', { name: 'More' })).getByRole('menuitem', { name: 'Auto merge' }));
	}

	async function autoMerge(outcome: Outcome) {
		vi.useFakeTimers();
		setup(thread({ task: { ...thread().task, status: 'REVIEW' } }), { k1: outcome });
		await act(() => vi.advanceTimersByTimeAsync(0));
		await chooseAutoMerge();
		// The poll's first tick reads the outcome.
		await act(() => vi.advanceTimersByTimeAsync(POLL_MS));
	}
	const sentList = () => screen.queryByRole('list', { name: 'Commands sent' });
	const startButton = () => screen.queryByRole('button', { name: 'Skip to Run ▸' });
	/** Skip to Run, then the run settings panel's Start, its settings unchanged. */
	async function startFromPanel() {
		await fireEvent.click(startButton()!);
		await fireEvent.click(within(screen.getByRole('form', { name: 'Run settings' })).getByRole('button', { name: 'Start' }));
	}

	/** Starts a backlog task whose start Gordon recorded; loadSide answers the page's reads around the thread. */
	async function start(loadSide?: LoadSide) {
		vi.useFakeTimers();
		setup(thread({ task: { ...thread().task, status: 'BACKLOG' } }), { k1: { state: 'recorded' } }, loadSide);
		await act(() => vi.advanceTimersByTimeAsync(0));
		await startFromPanel();
		await act(() => vi.advanceTimersByTimeAsync(POLL_MS));
	}

	it('offers no Skip to Run once its start is recorded, though the task still reads as not started', async () => {
		await start();
		expect(within(sentList()!).getByRole('status').textContent).toBe('done');
		expect(startButton()).toBeNull();
		// Its line gone, the page shows the task as it reads: still in the backlog.
		await act(() => vi.advanceTimersByTimeAsync(CREATED_NOTICE_MS));
		expect(sentList()).toBeNull();
		expect(startButton()).not.toBeNull();
	});

	it('reads the task again once a command is decided, without waiting for the stream', async () => {
		let started = false;
		const loadSide = vi.fn<LoadSide>(async (side) => (started ? { ...side, task: { ...side.task, status: 'RUNNING' } } : side));
		vi.useFakeTimers();
		setup(thread({ task: { ...thread().task, status: 'BACKLOG' } }), { k1: { state: 'recorded' } }, loadSide);
		await act(() => vi.advanceTimersByTimeAsync(0));
		const reads = loadSide.mock.calls.length;
		await startFromPanel();
		started = true;
		await act(() => vi.advanceTimersByTimeAsync(POLL_MS));
		expect(loadSide).toHaveBeenCalledTimes(reads + 1);
		await act(() => vi.advanceTimersByTimeAsync(CREATED_NOTICE_MS));
		expect(sentList()).toBeNull();
		expect(startButton()).toBeNull();
		// A later poll reads nothing again: the command was decided once.
		await act(() => vi.advanceTimersByTimeAsync(POLL_MS * 4));
		expect(loadSide).toHaveBeenCalledTimes(reads + 1);
	});

	it('does not read the task again while a command waits', async () => {
		const loadSide = vi.fn<LoadSide>(async (side) => side);
		vi.useFakeTimers();
		setup(thread({ task: { ...thread().task, status: 'REVIEW' } }), {}, loadSide);
		await act(() => vi.advanceTimersByTimeAsync(0));
		const reads = loadSide.mock.calls.length;
		await chooseAutoMerge();
		await act(() => vi.advanceTimersByTimeAsync(POLL_MS * 4));
		expect(loadSide).toHaveBeenCalledTimes(reads);
	});

	it('clears a done command once CREATED_NOTICE_MS passed, as a created task\'s notice', async () => {
		await autoMerge({ state: 'recorded' });
		expect(within(sentList()!).getByRole('status').textContent).toBe('done');
		// The fade starts at the tick that read the outcome.
		await act(() => vi.advanceTimersByTimeAsync(CREATED_NOTICE_MS - 1));
		expect(sentList()).not.toBeNull();
		await act(() => vi.advanceTimersByTimeAsync(1));
		expect(sentList()).toBeNull();
	});

	/** Expects the sent list to stay until COMMAND_PROBLEM_MS passed since its outcome was read, then go. */
	async function clearsAfterProblemMs() {
		await act(() => vi.advanceTimersByTimeAsync(COMMAND_PROBLEM_MS - 1));
		expect(sentList()).not.toBeNull();
		await act(() => vi.advanceTimersByTimeAsync(1));
		expect(sentList()).toBeNull();
	}

	it('clears a refused command once COMMAND_PROBLEM_MS passed, with no Dismiss', async () => {
		await autoMerge({ state: 'refused', unchanged: false, reason: 'state-mismatch' });
		expect(within(sentList()!).getByRole('alert').textContent).toBe('refused: state-mismatch');
		expect(within(sentList()!).queryByRole('button', { name: 'Dismiss' })).toBeNull();
		await clearsAfterProblemMs();
	});

	it('clears a failed command once COMMAND_PROBLEM_MS passed', async () => {
		await autoMerge({ state: 'failed', reason: 'state-unavailable: down' });
		expect(within(sentList()!).getByRole('alert').textContent).toBe('failed: state-unavailable: down');
		await clearsAfterProblemMs();
	});

	it('clears a command Gordon gave no answer for once COMMAND_PROBLEM_MS passed', async () => {
		await autoMerge({ state: 'waiting' });
		// The tick that reaches the poll limit settles it as unknown; the fade starts there.
		await act(() => vi.advanceTimersByTimeAsync(STORED_OUTCOME_POLL_LIMIT_MS - POLL_MS));
		expect(within(sentList()!).getByRole('status').textContent).toBe(UNKNOWN_OUTCOME_TEXT);
		await clearsAfterProblemMs();
	});

	it('clears a command Gordon did not store once COMMAND_PROBLEM_MS passed', async () => {
		vi.useFakeTimers();
		const { commands } = setup(thread({ task: { ...thread().task, status: 'REVIEW' } }), {});
		vi.mocked(commands.command).mockRejectedValueOnce(new Error('database unavailable'));
		await act(() => vi.advanceTimersByTimeAsync(0));
		await chooseAutoMerge();
		await act(() => vi.advanceTimersByTimeAsync(0));
		expect(within(sentList()!).getByRole('alert').textContent).toBe('not sent: database unavailable');
		await clearsAfterProblemMs();
	});

	it('shows a command Gordon gave up on as failed, with why, once its row says so', async () => {
		const { commands } = setup(thread({ task: { ...thread().task, status: 'REVIEW' } }), {
			k1: { state: 'failed', reason: 'state-unavailable: down' }
		});
		await wait();
		await chooseAutoMerge();
		await wait();
		const sent = () => screen.getByRole('list', { name: 'Commands sent' });
		expect(sent().textContent).toContain('sent · waiting for Gordon to decide');
		await wait(POLL_MS * 4);
		expect(commands.outcome).toHaveBeenCalledWith('1', 'k1');
		expect(within(sent()).getByRole('alert').textContent).toBe('failed: state-unavailable: down');
		await fireEvent.click(screen.getByRole('button', { name: 'More ▾' }));
		const item = within(screen.getByRole('menu', { name: 'More' })).getByRole('menuitem', { name: 'Auto merge' });
		expect(item.getAttribute('aria-disabled')).toBeNull();
	});

	it('keeps a message its row says was refused in the box, and stops asking', async () => {
		const { commands } = setup(thread(), { k1: { state: 'refused', unchanged: false, reason: 'project-not-configured' } });
		await wait();
		await fireEvent.input(screen.getByRole('textbox', { name: 'Message' }), { target: { value: 'go' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Chat' }));
		await wait(POLL_MS * 4);
		const pending = screen.getByRole('list', { name: 'Messages being sent' });
		expect(within(pending).getByRole('alert').textContent).toBe('refused: project-not-configured');
		const asked = vi.mocked(commands.outcome).mock.calls.length;
		await wait(POLL_MS * 4);
		expect(vi.mocked(commands.outcome).mock.calls.length).toBe(asked);
	});

	it('takes the transcript over the row: a recorded message leaves the box for the thread', async () => {
		const { commands, emit } = setup(thread(), {});
		await wait();
		await fireEvent.input(screen.getByRole('textbox', { name: 'Message' }), { target: { value: 'why?' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Chat' }));
		await wait();
		await emit('entry', entry(10, { source: 'gordon', kind: 'owner_message', detail: 'ask', body: 'why?', key: commandKey(1001, 'k1') }));
		await wait(POLL_MS * 4);
		expect(screen.queryByRole('list', { name: 'Messages being sent' })).toBeNull();
		expect(commands.outcome).not.toHaveBeenCalled();
	});

	it('does not offer Send to agent on a task not started', async () => {
		setup(thread({ task: { ...thread().task, status: 'BACKLOG' }, messageModes: ['ASK', 'NOTE'] }), {});
		await wait();
		expect(screen.queryByRole('button', { name: 'Send to agent' })).toBeNull();
	});

	it('says Send to agent on a running task runs the agent', async () => {
		setup(thread(), {});
		await wait();
		expect(screen.getByRole('button', { name: 'Send to agent' }).className).not.toContain('primary');
		expect(screen.getByRole('button', { name: 'Chat' }).className).toContain('primary');
		expect(document.querySelector('.reply .hint')?.textContent?.trim()).toBe(DO_HINTS.work);
	});
});
