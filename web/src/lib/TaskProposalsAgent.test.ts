// A waiting proposal's agent changed on its parent's page: sent to the
// proposal's task, followed until Gordon says what it did.
import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Outcome, Receipt } from './commands';
import type { ReadOutcome } from './decision.svelte';
import type { AgentSubtasks } from './subtasks';
import TaskProposals from './TaskProposals.svelte';

const POLL_MS = 1_000;
const POLL_LIMIT_MS = 3_000;
const AGENTS = ['claude-opus', 'gpt-astra'];
const SUBTASKS: AgentSubtasks = {
	proposals: [
		{ id: '1', title: 'Split', mode: 'DO', state: 'PROPOSED', task: '21', blockedBy: [], outcome: null, agent: 'claude-opus' }
	],
	wake: null
};

type SetAgent = (task: string, key: string, agent: string) => Promise<Receipt>;

function setup(setAgent: SetAgent | undefined, outcome?: ReadOutcome) {
	const ondecided = vi.fn();
	render(TaskProposals, {
		id: '10',
		ownProposal: null,
		agentSubtasks: SUBTASKS,
		outcome,
		newKey: () => 'k1',
		ondecided,
		pollMs: POLL_MS,
		pollLimitMs: POLL_LIMIT_MS,
		agents: AGENTS,
		setAgent
	});
	return { ondecided };
}

async function settle() {
	await act(() => Promise.resolve());
}

async function elapse(ms: number) {
	await act(() => vi.advanceTimersByTimeAsync(ms));
}

async function chooseAstra() {
	await fireEvent.change(screen.getByRole('combobox', { name: 'Change agent' }), { target: { value: 'gpt-astra' } });
	await settle();
}

describe('TaskProposals agent', () => {
	beforeEach(() => {
		vi.useFakeTimers();
	});
	afterEach(() => {
		vi.useRealTimers();
	});

	it('offers no agent select without setAgent, and names the agent', () => {
		setup(undefined);
		expect(screen.queryByRole('combobox')).toBeNull();
		expect(screen.getByText('agent claude-opus')).toBeTruthy();
	});

	it("sends the change to the proposal's task, then says Gordon applied it and reads the page again", async () => {
		const setAgent = vi.fn<SetAgent>(async (task) => ({ task, command: 'set-agent', duplicate: false }));
		const outcome = vi.fn<ReadOutcome>(async () => ({ state: 'recorded' }) as Outcome);
		const { ondecided } = setup(setAgent, outcome);
		await chooseAstra();
		expect(setAgent).toHaveBeenCalledExactlyOnceWith('21', 'k1', 'gpt-astra');
		expect(screen.getByRole('status').textContent).toBe('Agent change for “Split” sent: waiting for Gordon.');
		expect(ondecided).toHaveBeenCalledTimes(1);
		await elapse(POLL_MS);
		expect(outcome).toHaveBeenCalledExactlyOnceWith('21', 'k1');
		expect(screen.getByRole('status').textContent).toBe('Agent of “Split” changed.');
		expect(ondecided).toHaveBeenCalledTimes(2);
	});

	it('says why Gordon refused it, as an alert', async () => {
		const setAgent = vi.fn<SetAgent>(async (task) => ({ task, command: 'set-agent', duplicate: false }));
		const outcome = vi.fn<ReadOutcome>(async () => ({ state: 'refused', unchanged: false, reason: 'run-active' }) as Outcome);
		const { ondecided } = setup(setAgent, outcome);
		await chooseAstra();
		await elapse(POLL_MS);
		expect(screen.getByRole('alert').textContent).toBe('Gordon refused the agent change for “Split”: run-active.');
		expect(ondecided).toHaveBeenCalledTimes(1);
	});

	it('says why the change could not be sent', async () => {
		const setAgent = vi.fn<SetAgent>(async () => {
			throw new Error('offline');
		});
		setup(setAgent);
		await chooseAstra();
		expect(screen.getByRole('alert').textContent).toBe('Could not send the agent change: offline');
	});
});
