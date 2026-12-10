// The owner's go or no-go on a task's page: the banner of an agent's
// subtask waiting for it, and the Agent subtasks panel of a parent whose
// proposals wait.
import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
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
	over: Partial<{ ownProposal: OwnProposal | null; agentSubtasks: AgentSubtasks; decide: Decide | undefined }> = {}
) {
	const decide =
		'decide' in over
			? over.decide
			: vi.fn<Decide>(async (d, id) => ({ task: id, command: `${d}-subtasks`, duplicate: false }));
	const ondecided = vi.fn();
	const props = {
		id: '10',
		ownProposal: over.ownProposal === undefined ? PROPOSED : over.ownProposal,
		agentSubtasks: over.agentSubtasks ?? NONE,
		decide,
		newKey: () => 'k1',
		ondecided,
		pollMs: POLL_MS,
		pollLimitMs: POLL_LIMIT_MS
	};
	const { rerender } = render(TaskProposals, props);
	/** The page read its surroundings again: the component gets what it read. */
	const read = (side: { ownProposal?: OwnProposal | null; agentSubtasks?: AgentSubtasks }) =>
		rerender({ ...props, ...side });
	return { decide, ondecided, read };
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
		expect(within(b).getAllByRole('button').map((x) => x.textContent?.trim())).toEqual(['Approve', 'Reject']);
	});

	it.each([
		['Approve', 'approve', 'Go for 1 proposal sent.'],
		['Reject', 'reject', 'No-go for 1 proposal sent.']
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
		await fireEvent.click(screen.getByRole('button', { name: 'Approve' }));
		await settle();
		expect(screen.getByRole('status').textContent).toBe('Go for 1 proposal was already sent.');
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

	it('waits while a decision is under way', async () => {
		let answer: (v: { task: string; command: string; duplicate: boolean }) => void = () => undefined;
		const decide = vi.fn<Decide>(() => new Promise((r) => (answer = r)));
		setup({ decide });
		await fireEvent.click(screen.getByRole('button', { name: 'Approve' }));
		const approve = screen.getByRole<HTMLButtonElement>('button', { name: 'Approve' });
		expect(approve.disabled).toBe(true);
		await fireEvent.click(screen.getByRole('button', { name: 'Reject' }));
		expect(decide).toHaveBeenCalledOnce();
		answer({ task: '3', command: 'approve-subtasks', duplicate: false });
		await settle();
		expect(approve.disabled).toBe(false);
	});

	it.each(['APPROVED', 'REJECTED', 'FAILED'] as const)('is hidden once the proposal is %s', (state) => {
		setup({ ownProposal: { ...PROPOSED, state } });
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
		await fireEvent.click(within(rows[2]).getByRole('button', { name: 'Approve' }));
		await settle();
		expect(decide).toHaveBeenCalledExactlyOnceWith('approve', '10', 'k1', ['5']);
		expect(screen.getByRole('status').textContent).toBe('Go for 1 proposal sent.');
	});

	it.each([
		['Approve all 2', 'approve', 'Go for 2 proposals sent.'],
		['Reject all 2', 'reject', 'No-go for 2 proposals sent.']
	] as const)('%s decides the proposals it shows', async (button, decision, message) => {
		const { decide } = setup({ ownProposal: null, agentSubtasks: subtasks });
		await fireEvent.click(screen.getByRole('button', { name: button }));
		await settle();
		expect(decide).toHaveBeenCalledExactlyOnceWith(decision, '10', 'k1', ['1', '5']);
		expect(screen.getByRole('status').textContent).toBe(message);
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
			'Approve',
			'Reject',
			'Approve',
			'Reject',
			'Approve',
			'Reject',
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
		await fireEvent.click(screen.getByRole('button', { name: 'Approve' }));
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
		await fireEvent.click(screen.getByRole('button', { name: 'Approve' }));
		await settle();
		await elapse(POLL_LIMIT_MS + 3 * POLL_MS);
		expect(ondecided).toHaveBeenCalledTimes(1 + POLL_LIMIT_MS / POLL_MS);
	});

	it('does not read while the page is hidden', async () => {
		vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
		const { ondecided } = setup();
		await fireEvent.click(screen.getByRole('button', { name: 'Approve' }));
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
		await fireEvent.click(screen.getByRole('button', { name: 'Approve' }));
		await settle();
		await elapse(2 * POLL_MS);
		expect(ondecided).not.toHaveBeenCalled();
	});
});
