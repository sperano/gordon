// The owner's go or no-go on a task's page: the banner of an agent's
// subtask waiting for it, and the Agent subtasks panel of a parent whose
// proposals wait.
import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Outcome } from './commands';
import type { ReadOutcome } from './decision.svelte';
import type { AgentSubtasks, Decision, OwnProposal, SubtaskProposal } from './subtasks';
import TaskProposals from './TaskProposals.svelte';

const PROPOSED: OwnProposal = { id: '8', state: 'PROPOSED', parent: { id: '3', title: 'Epic' } };
const NONE: AgentSubtasks = { proposals: [], wake: null };
const POLL_MS = 1_000;
const POLL_LIMIT_MS = 3_000;

function proposal(id: string, over: Partial<SubtaskProposal> = {}): SubtaskProposal {
	return { id, title: `P${id}`, mode: 'DO', state: 'PROPOSED', task: null, blockedBy: [], outcome: null, ...over };
}

type Decide = (decision: Decision, id: string, key: string, proposals: string[]) => Promise<{
	task: string;
	command: string;
	duplicate: boolean;
}>;

function setup(
	over: Partial<{
		ownProposal: OwnProposal | null;
		agentSubtasks: AgentSubtasks;
		decide: Decide | undefined;
		outcome: ReadOutcome;
		newKey: () => string;
		closed: boolean;
		archived: boolean;
	}> = {}
) {
	const decide =
		'decide' in over
			? over.decide
			: vi.fn<Decide>(async (d, id) => ({ task: id, command: `${d}-subtasks`, duplicate: false }));
	const ondecided = vi.fn();
	const props = {
		id: '10',
		ownProposal: over.ownProposal === undefined ? PROPOSED : over.ownProposal,
		closed: over.closed ?? false,
		archived: over.archived ?? false,
		agentSubtasks: over.agentSubtasks ?? NONE,
		decide,
		outcome: over.outcome,
		newKey: over.newKey ?? (() => 'k1'),
		ondecided,
		pollMs: POLL_MS,
		pollLimitMs: POLL_LIMIT_MS
	};
	const { rerender, unmount } = render(TaskProposals, props);
	/** The page read its surroundings again: the component gets what it read. */
	const read = (side: { ownProposal?: OwnProposal | null; agentSubtasks?: AgentSubtasks }) =>
		rerender({ ...props, ...side });
	return { decide, ondecided, read, unmount };
}

const banner = () => screen.queryByRole('region', { name: 'Waiting for your go' });

async function settle() {
	await act(() => Promise.resolve());
}

describe('TaskProposals banner', () => {
	it('says a proposed subtask waits for the go, naming its parent', () => {
		setup();
		const b = banner()!;
		expect(b.textContent!.replace(/\s+/g, ' ')).toContain('The agent of Epic proposed this subtask: it does not start until you approve it.');
		expect(within(b).getByRole('link', { name: 'Epic' }).getAttribute('href')).toBe('/tasks/3');
		expect(within(b).getAllByRole('button').map((x) => x.textContent?.trim())).toEqual(['Approve subtask', 'Reject']);
	});

	it('says a standalone task an ask proposed waits for the go and then its start, naming the asking task', async () => {
		const { decide } = setup({ ownProposal: { ...PROPOSED, standalone: true } });
		const b = banner()!;
		expect(b.textContent!.replace(/\s+/g, ' ')).toContain(
			'A chat message on Epic proposed this task: it does not start until you approve it, then start it.'
		);
		expect(within(b).getAllByRole('button').map((x) => x.textContent?.trim())).toEqual(['Approve task', 'Reject']);
		expect(b.textContent).not.toContain('subtask');
		await fireEvent.click(within(b).getByRole('button', { name: 'Approve task' }));
		expect(decide).toHaveBeenCalledWith('approve', '3', 'k1', ['8']);
	});

	it.each([
		['Approve subtask', 'approve', 'Go for 1 proposal sent: waiting for Gordon to apply it.'],
		['Reject', 'reject', 'No-go for 1 proposal sent: waiting for Gordon to apply it.']
	] as const)('%s sends the decision on its parent with its proposal id', async (button, decision, message) => {
		const { decide, ondecided } = setup();
		await fireEvent.click(within(banner()!).getByRole('button', { name: button }));
		await settle();
		expect(decide).toHaveBeenCalledExactlyOnceWith(decision, '3', 'k1', ['8']);
		expect(screen.getByRole('status').textContent).toBe(message);
		expect(ondecided).toHaveBeenCalledOnce();
	});

	it('says a decision was already sent', async () => {
		setup({ decide: async (d, id) => ({ task: id, command: `${d}-subtasks`, duplicate: true }) });
		await fireEvent.click(screen.getByRole('button', { name: 'Approve subtask' }));
		await settle();
		expect(screen.getByRole('status').textContent).toBe('Go for 1 proposal was already sent: waiting for Gordon to apply it.');
	});

	it('says why a decision could not be sent, and reads nothing again', async () => {
		const { ondecided } = setup({
			decide: async () => {
				throw new Error('HTTP 502');
			}
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Reject' }));
		await settle();
		const alert = screen.getByRole('alert');
		expect(alert.textContent).toBe('Could not send the decision: HTTP 502');
		expect(document.activeElement).toBe(alert);
		expect(screen.queryByRole('status')).toBeNull();
		expect(ondecided).not.toHaveBeenCalled();
	});

	it('drops its buttons as soon as one is clicked, and keeps them gone once the decision is sent', async () => {
		let answer: (v: { task: string; command: string; duplicate: boolean }) => void = () => undefined;
		const decide = vi.fn<Decide>(() => new Promise((r) => (answer = r)));
		setup({ decide });
		await fireEvent.click(screen.getByRole('button', { name: 'Approve subtask' }));
		expect(within(banner()!).queryAllByRole('button')).toEqual([]);
		expect(decide).toHaveBeenCalledOnce();
		answer({ task: '3', command: 'approve-subtasks', duplicate: false });
		await settle();
		expect(within(banner()!).queryAllByRole('button')).toEqual([]);
		expect(screen.getByRole('status').textContent).toBe('Go for 1 proposal sent: waiting for Gordon to apply it.');
	});

	it('gives its buttons back when the decision could not be sent', async () => {
		setup({
			decide: async () => {
				throw new Error('HTTP 502');
			}
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Approve subtask' }));
		await settle();
		const buttons = within(banner()!).getAllByRole<HTMLButtonElement>('button');
		expect(buttons.map((b) => [b.textContent?.trim(), b.disabled])).toEqual([
			['Approve subtask', false],
			['Reject', false]
		]);
	});

	it.each(['APPROVED', 'REJECTED', 'FAILED'] as const)('is hidden once the proposal is %s', (state) => {
		setup({ ownProposal: { ...PROPOSED, state } });
		expect(banner()).toBeNull();
		expect(screen.queryAllByRole('button')).toEqual([]);
	});

	it.each([
		['closed', { closed: true }],
		['archived', { archived: true }]
	] as const)('is hidden on a subtask %s before the go', (_name, over) => {
		setup(over);
		expect(banner()).toBeNull();
		expect(screen.queryAllByRole('button')).toEqual([]);
	});

	it('is hidden on a task that is no agent subtask', () => {
		setup({ ownProposal: null });
		expect(banner()).toBeNull();
	});

	it('offers no decision when Gordon does not hold the parent', () => {
		setup({ ownProposal: { ...PROPOSED, parent: null } });
		expect(banner()!.textContent!.replace(/\s+/g, ' ')).toContain('Gordon does not hold its parent: it cannot be decided here.');
		expect(screen.queryAllByRole('button')).toEqual([]);
	});

	it('only reads without a decide', () => {
		setup({ decide: undefined });
		for (const b of within(banner()!).getAllByRole<HTMLButtonElement>('button')) {
			expect(b.disabled).toBe(true);
		}
	});
});

describe('TaskProposals panel', () => {
	const subtasks: AgentSubtasks = {
		proposals: [proposal('1'), proposal('2', { state: 'APPROVED', task: '22' }), proposal('5')],
		wake: null
	};
	const panel = () => screen.queryByRole('region', { name: 'Agent subtasks' });

	it('decides one proposal on the task the page shows', async () => {
		const { decide } = setup({ ownProposal: null, agentSubtasks: subtasks });
		const rows = within(panel()!).getAllByRole('listitem');
		await fireEvent.click(within(rows[2]).getByRole('button', { name: 'Approve subtask' }));
		await settle();
		expect(decide).toHaveBeenCalledExactlyOnceWith('approve', '10', 'k1', ['5']);
		expect(screen.getByRole('status').textContent).toBe('Go for 1 proposal sent: waiting for Gordon to apply it.');
	});

	it('drops the buttons of a decided proposal, and keeps them gone after the next decision', async () => {
		const { decide } = setup({ ownProposal: null, agentSubtasks: subtasks });
		const rows = () => within(panel()!).getAllByRole('listitem');
		await fireEvent.click(within(rows()[2]).getByRole('button', { name: 'Approve subtask' }));
		await settle();
		expect(within(rows()[2]).queryAllByRole('button')).toEqual([]);
		expect(screen.getAllByRole('button', { name: /all/ }).map((b) => b.textContent)).toEqual(['Approve all and start']);
		await fireEvent.click(within(rows()[0]).getByRole('button', { name: 'Reject' }));
		await settle();
		expect(decide).toHaveBeenLastCalledWith('reject', '10', 'k1', ['1']);
		expect(within(panel()!).queryAllByRole('button')).toEqual([]);
	});

	it('approves all and starts the chain in one decision', async () => {
		const { decide } = setup({ ownProposal: null, agentSubtasks: subtasks });
		await fireEvent.click(screen.getByRole('button', { name: 'Approve all and start' }));
		await settle();
		expect(decide).toHaveBeenCalledExactlyOnceWith('start', '10', 'k1', ['1', '5']);
		expect(screen.getByRole('status').textContent).toBe('Go and start for 2 proposals sent: waiting for Gordon to apply it.');
	});

	it.each([
		['archived', { archived: true }],
		['closed', { closed: true }]
	])('offers no approve all and start on a task %s', (_name, over) => {
		setup({ ownProposal: null, agentSubtasks: subtasks, ...over });
		expect(screen.queryByRole('button', { name: 'Approve all and start' })).toBeNull();
		expect(screen.getByRole('button', { name: 'Approve all 2' })).toBeTruthy();
	});

	it.each([
		['Approve all 2', 'approve', 'Go for 2 proposals sent: waiting for Gordon to apply it.'],
		['Reject all 2', 'reject', 'No-go for 2 proposals sent: waiting for Gordon to apply it.']
	] as const)('%s decides the proposals it shows', async (button, decision, message) => {
		const { decide } = setup({ ownProposal: null, agentSubtasks: subtasks });
		await fireEvent.click(screen.getByRole('button', { name: button }));
		await settle();
		expect(decide).toHaveBeenCalledExactlyOnceWith(decision, '10', 'k1', ['1', '5']);
		expect(screen.getByRole('status').textContent).toBe(message);
	});

	it('decides the proposals of an archived task', async () => {
		const { decide } = setup({ ownProposal: null, agentSubtasks: subtasks, archived: true });
		await fireEvent.click(within(panel()!).getByRole('button', { name: 'Reject all 2' }));
		await settle();
		expect(decide).toHaveBeenCalledExactlyOnceWith('reject', '10', 'k1', ['1', '5']);
		expect(screen.getByRole('status').textContent).toBe('No-go for 2 proposals sent: waiting for Gordon to apply it.');
	});

	it.each([
		['only decided proposals', { proposals: [proposal('2', { state: 'APPROVED', task: '22' })], wake: null }],
		['no proposal', NONE]
	])('is hidden with %s', (_name, agentSubtasks) => {
		setup({ ownProposal: null, agentSubtasks });
		expect(panel()).toBeNull();
		expect(screen.queryAllByRole('button')).toEqual([]);
	});
});

describe('TaskProposals from the keyboard', () => {
	it('reaches every decision as a focusable button and focuses the outcome after it', async () => {
		setup({ agentSubtasks: { proposals: [proposal('1'), proposal('5')], wake: null } });
		const buttons = screen.getAllByRole<HTMLButtonElement>('button');
		expect(buttons.map((b) => b.textContent?.trim())).toEqual([
			'Approve subtask',
			'Reject',
			'Approve subtask',
			'Reject',
			'Approve subtask',
			'Reject',
			'Approve all and start',
			'Approve all 2',
			'Reject all 2'
		]);
		for (const b of buttons) {
			expect(b.tagName).toBe('BUTTON');
			expect(b.type).toBe('button');
			expect(b.tabIndex).toBe(0);
			b.focus();
			expect(document.activeElement).toBe(b);
		}
		buttons[0].focus();
		await fireEvent.click(buttons[0]);
		await settle();
		expect(document.activeElement).toBe(screen.getByRole('status'));
	});
});

describe('TaskProposals after a sent decision', () => {
	beforeEach(() => {
		vi.useFakeTimers();
	});
	afterEach(() => {
		vi.restoreAllMocks();
		vi.useRealTimers();
	});

	async function elapse(ms: number) {
		await act(() => vi.advanceTimersByTime(ms));
	}

	it('reads again until the subtask is decided, then stops', async () => {
		const { ondecided, read } = setup();
		await fireEvent.click(screen.getByRole('button', { name: 'Approve subtask' }));
		await settle();
		expect(ondecided).toHaveBeenCalledTimes(1);
		await elapse(POLL_MS);
		expect(ondecided).toHaveBeenCalledTimes(2);
		await read({ ownProposal: { ...PROPOSED, state: 'APPROVED' } });
		await elapse(2 * POLL_MS);
		expect(ondecided).toHaveBeenCalledTimes(2);
	});

	it('reads again until every proposal the panel sent is decided', async () => {
		const both: AgentSubtasks = { proposals: [proposal('1'), proposal('5')], wake: null };
		const { ondecided, read } = setup({ ownProposal: null, agentSubtasks: both });
		await fireEvent.click(screen.getByRole('button', { name: 'Approve all 2' }));
		await settle();
		await read({ agentSubtasks: { ...both, proposals: [proposal('1', { state: 'APPROVED' }), proposal('5')] } });
		await elapse(POLL_MS);
		expect(ondecided).toHaveBeenCalledTimes(2);
		await read({ agentSubtasks: { ...both, proposals: [proposal('1', { state: 'APPROVED' }), proposal('5', { state: 'APPROVED' })] } });
		await elapse(2 * POLL_MS);
		expect(ondecided).toHaveBeenCalledTimes(2);
	});

	it('stops reading once the limit passes', async () => {
		const { ondecided } = setup();
		await fireEvent.click(screen.getByRole('button', { name: 'Approve subtask' }));
		await settle();
		await elapse(POLL_LIMIT_MS + 3 * POLL_MS);
		expect(ondecided).toHaveBeenCalledTimes(1 + POLL_LIMIT_MS / POLL_MS);
	});

	it('does not read while the page is hidden', async () => {
		vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
		const { ondecided } = setup();
		await fireEvent.click(screen.getByRole('button', { name: 'Approve subtask' }));
		await settle();
		await elapse(2 * POLL_MS);
		expect(ondecided).toHaveBeenCalledTimes(1);
	});

	it('does not read again after a failed decision', async () => {
		const { ondecided } = setup({
			decide: async () => {
				throw new Error('HTTP 502');
			}
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Approve subtask' }));
		await settle();
		await elapse(2 * POLL_MS);
		expect(ondecided).not.toHaveBeenCalled();
	});
});

describe('TaskProposals says what became of a sent decision', () => {
	beforeEach(() => {
		vi.useFakeTimers();
	});
	afterEach(() => {
		vi.useRealTimers();
	});

	async function elapse(ms: number) {
		await act(() => vi.advanceTimersByTimeAsync(ms));
	}

	/** An outcome reader answering each of answers in turn, then the last. */
	function answering(...answers: Outcome[]) {
		let i = 0;
		return vi.fn<ReadOutcome>(async () => answers[Math.min(i++, answers.length - 1)]);
	}

	async function approve() {
		await fireEvent.click(screen.getByRole('button', { name: 'Approve subtask' }));
		await settle();
	}

	it("asks the parent's command under the decision's key", async () => {
		const outcome = answering({ state: 'waiting' });
		setup({ outcome });
		await approve();
		await elapse(POLL_MS);
		expect(outcome).toHaveBeenCalledExactlyOnceWith('3', 'k1');
		expect(screen.getByRole('status').textContent).toBe('Go for 1 proposal sent: waiting for Gordon to apply it.');
	});

	it('starts no poll when the page goes while the decision is sent', async () => {
		let answer: () => void = () => undefined;
		const decide = vi.fn<Decide>(
			(d, id) => new Promise((r) => (answer = () => r({ task: id, command: `${d}-subtasks`, duplicate: false })))
		);
		const outcome = answering({ state: 'recorded' });
		const { unmount } = setup({ decide, outcome });
		await fireEvent.click(screen.getByRole('button', { name: 'Approve subtask' }));
		expect(decide).toHaveBeenCalledOnce();
		unmount();
		answer();
		await elapse(POLL_LIMIT_MS);
		expect(outcome).not.toHaveBeenCalled();
	});

	it('says approved once the command is recorded, and reads the page again', async () => {
		const { ondecided } = setup({ outcome: answering({ state: 'waiting' }, { state: 'recorded' }) });
		await approve();
		await elapse(POLL_MS);
		const before = ondecided.mock.calls.length;
		await elapse(POLL_MS);
		expect(screen.getByRole('status').textContent).toBe('1 proposal approved.');
		// The recorded answer reads the page at once, besides the page's own poll tick.
		expect(ondecided.mock.calls.length).toBe(before + 2);
	});

	it('says rejected once the page shows the proposal decided, before the command answers', async () => {
		const { read } = setup({ outcome: answering({ state: 'waiting' }) });
		await fireEvent.click(screen.getByRole('button', { name: 'Reject' }));
		await settle();
		await read({ ownProposal: { ...PROPOSED, state: 'REJECTED' } });
		expect(screen.getByRole('status').textContent).toBe('1 proposal rejected.');
	});

	it('says why it was refused, and stops reading the page', async () => {
		const { ondecided } = setup({
			outcome: answering({ state: 'refused', unchanged: false, reason: 'unknown-proposal' })
		});
		await approve();
		await elapse(POLL_MS);
		const alert = screen.getByRole('alert');
		expect(alert.textContent).toBe('Go for 1 proposal refused: unknown-proposal.');
		expect(alert.className).toContain('danger');
		const calls = ondecided.mock.calls.length;
		await elapse(3 * POLL_MS);
		expect(ondecided).toHaveBeenCalledTimes(calls);
		expect(within(banner()!).getAllByRole('button').map((b) => b.textContent?.trim())).toEqual(['Approve subtask', 'Reject']);
	});

	it('says a decision that changed nothing as a status, not an alert', async () => {
		setup({ outcome: answering({ state: 'refused', unchanged: true, reason: 'proposals-decided' }) });
		await approve();
		await elapse(POLL_MS);
		expect(screen.queryByRole('alert')).toBeNull();
		expect(screen.getByRole('status').textContent).toBe('Go for 1 proposal changed nothing: proposals-decided.');
	});

	it('says why it failed', async () => {
		setup({ outcome: answering({ state: 'failed', reason: 'dead-lettered' }) });
		await approve();
		await elapse(POLL_MS);
		expect(screen.getByRole('alert').textContent).toBe('Go for 1 proposal failed: dead-lettered.');
	});

	it('says Gordon has not said once the limit passes', async () => {
		const outcome = answering({ state: 'waiting' });
		setup({ outcome });
		await approve();
		await elapse(POLL_LIMIT_MS + 2 * POLL_MS);
		expect(outcome).toHaveBeenCalledTimes(POLL_LIMIT_MS / POLL_MS);
		expect(screen.getByRole('status').textContent).toBe(
			'Go for 1 proposal sent, but Gordon has not said what became of it: look at the task.'
		);
	});

	it('forgets the last outcome when a new decision is sent', async () => {
		const outcome = answering({ state: 'refused', unchanged: false, reason: 'task-done' }, { state: 'waiting' });
		setup({ outcome });
		await approve();
		await elapse(POLL_MS);
		expect(screen.getByRole('alert').textContent).toBe('Go for 1 proposal refused: task-done.');
		await fireEvent.click(screen.getByRole('button', { name: 'Reject' }));
		await settle();
		expect(screen.queryByRole('alert')).toBeNull();
		expect(screen.getByRole('status').textContent).toBe('No-go for 1 proposal sent: waiting for Gordon to apply it.');
	});

	it('gives the buttons back when an earlier decision is refused after a later one is sent', async () => {
		const keys = ['a', 'b'];
		const answers: Record<string, Outcome[]> = {
			a: [{ state: 'waiting' }, { state: 'refused', unchanged: false, reason: 'task-done' }],
			b: [{ state: 'waiting' }]
		};
		const outcome = vi.fn<ReadOutcome>(async (_task, key) => answers[key].shift() ?? { state: 'waiting' });
		const subtasks: AgentSubtasks = { proposals: [proposal('1'), proposal('5')], wake: null };
		setup({ ownProposal: null, agentSubtasks: subtasks, outcome, newKey: () => keys.shift()! });
		const rows = () => within(screen.getByRole('region', { name: 'Agent subtasks' })).getAllByRole('listitem');
		await fireEvent.click(within(rows()[0]).getByRole('button', { name: 'Approve subtask' }));
		await settle();
		await elapse(POLL_MS);
		await fireEvent.click(within(rows()[1]).getByRole('button', { name: 'Reject' }));
		await settle();
		expect(within(rows()[0]).queryAllByRole('button')).toEqual([]);
		await elapse(POLL_MS);
		expect(outcome).toHaveBeenCalledWith('10', 'a');
		expect(within(rows()[0]).getAllByRole('button').map((b) => b.textContent?.trim())).toEqual(['Approve subtask', 'Reject']);
		expect(within(rows()[1]).queryAllByRole('button')).toEqual([]);
		expect(screen.getByRole('status').textContent).toBe('No-go for 1 proposal sent: waiting for Gordon to apply it.');
	});

	it('stops asking about an earlier decision when the page goes', async () => {
		const keys = ['a', 'b'];
		const outcome = answering({ state: 'waiting' });
		const subtasks: AgentSubtasks = { proposals: [proposal('1'), proposal('5')], wake: null };
		const { unmount } = setup({ ownProposal: null, agentSubtasks: subtasks, outcome, newKey: () => keys.shift()! });
		await fireEvent.click(screen.getAllByRole('button', { name: 'Approve subtask' })[0]);
		await settle();
		await fireEvent.click(screen.getAllByRole('button', { name: 'Reject' })[0]);
		await settle();
		const asked = () => outcome.mock.calls.filter(([, key]) => key === 'a').length;
		await elapse(POLL_MS);
		expect(asked()).toBe(1);
		unmount();
		await elapse(POLL_LIMIT_MS);
		expect(asked()).toBe(1);
	});

	/** Approves proposal 1 of the panel, then rejects proposal 5, whose sending fails. */
	async function approveThenFailedReject(outcome: ReadOutcome) {
		const keys = ['a', 'b'];
		const decide = vi.fn<Decide>(async (d, id) => {
			if (d === 'reject') {
				throw new Error('offline');
			}
			return { task: id, command: `${d}-subtasks`, duplicate: false };
		});
		const subtasks: AgentSubtasks = { proposals: [proposal('1'), proposal('5')], wake: null };
		const { ondecided } = setup({
			ownProposal: null,
			agentSubtasks: subtasks,
			decide,
			outcome,
			newKey: () => keys.shift()!
		});
		const rows = () => within(screen.getByRole('region', { name: 'Agent subtasks' })).getAllByRole('listitem');
		await fireEvent.click(within(rows()[0]).getByRole('button', { name: 'Approve subtask' }));
		await settle();
		await fireEvent.click(within(rows()[1]).getByRole('button', { name: 'Reject' }));
		await settle();
		return { ondecided, rows };
	}

	it('reads the page again when an earlier decision is recorded after a later one fails to send', async () => {
		const outcome = vi.fn<ReadOutcome>(async () => ({ state: 'recorded' }));
		const { ondecided, rows } = await approveThenFailedReject(outcome);
		// The later decision was not sent: only the earlier one's poll can read the page.
		const before = ondecided.mock.calls.length;
		await elapse(POLL_MS);
		expect(outcome).toHaveBeenCalledExactlyOnceWith('10', 'a');
		expect(ondecided).toHaveBeenCalledTimes(before + 1);
		expect(within(rows()[0]).queryAllByRole('button')).toEqual([]);
		await elapse(POLL_LIMIT_MS);
		expect(outcome).toHaveBeenCalledOnce();
		expect(ondecided).toHaveBeenCalledTimes(before + 1);
	});

	it('keeps the buttons gone when an earlier decision never answers', async () => {
		const outcome = vi.fn<ReadOutcome>(async () => ({ state: 'waiting' }));
		const { ondecided, rows } = await approveThenFailedReject(outcome);
		const before = ondecided.mock.calls.length;
		await elapse(POLL_LIMIT_MS + 2 * POLL_MS);
		expect(outcome).toHaveBeenCalledTimes(POLL_LIMIT_MS / POLL_MS);
		expect(ondecided).toHaveBeenCalledTimes(before);
		expect(within(rows()[0]).queryAllByRole('button')).toEqual([]);
		expect(within(rows()[1]).getAllByRole('button').map((b) => b.textContent?.trim())).toEqual(['Approve subtask', 'Reject']);
	});
});
