// A waiting proposal's cores and memory changed on its parent's page:
// sent to the proposal's task, followed until Gordon says what it did.
import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Outcome, Receipt, ResourceChoice } from './commands';
import type { ReadOutcome } from './decision.svelte';
import type { AgentSubtasks } from './subtasks';
import TaskProposals from './TaskProposals.svelte';

const POLL_MS = 1_000;
const POLL_LIMIT_MS = 3_000;
const CORES = [
	{ name: 'small', cores: 1, default: true },
	{ name: 'big', cores: 8, default: false }
];
const MEMORY = [{ name: 'hi', memory: '16Gi', default: false }];
const SUBTASKS: AgentSubtasks = {
	proposals: [
		{ id: '1', title: 'Split', mode: 'DO', state: 'PROPOSED', task: '21', blockedBy: [], outcome: null, cores: null }
	],
	wake: null
};

type SetResources = (task: string, key: string, choice: ResourceChoice) => Promise<Receipt>;

function setup(setResources: SetResources | undefined, outcome?: ReadOutcome) {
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
		coreChoices: CORES,
		memoryChoices: MEMORY,
		setResources
	});
	return { ondecided };
}

async function settle() {
	await act(() => Promise.resolve());
}

async function elapse(ms: number) {
	await act(() => vi.advanceTimersByTimeAsync(ms));
}

async function chooseBig() {
	await fireEvent.change(screen.getByRole('combobox', { name: 'Change cores' }), { target: { value: '1' } });
	await settle();
}

describe('TaskProposals resources', () => {
	beforeEach(() => {
		vi.useFakeTimers();
	});
	afterEach(() => {
		vi.useRealTimers();
	});

	it('offers no selects without setResources', () => {
		setup(undefined);
		expect(screen.queryByRole('combobox')).toBeNull();
	});

	it("sends the change to the proposal's task, then says Gordon applied it and reads the page again", async () => {
		const setResources = vi.fn<SetResources>(async (task) => ({ task, command: 'set-resources', duplicate: false }));
		const outcome = vi.fn<ReadOutcome>(async () => ({ state: 'recorded' }) as Outcome);
		const { ondecided } = setup(setResources, outcome);
		await chooseBig();
		expect(setResources).toHaveBeenCalledExactlyOnceWith('21', 'k1', { cores: 'big', memory: '' });
		expect(screen.getByRole('status').textContent).toBe('Resources change for “Split” sent: waiting for Gordon.');
		expect(ondecided).toHaveBeenCalledTimes(1);
		await elapse(POLL_MS);
		expect(outcome).toHaveBeenCalledExactlyOnceWith('21', 'k1');
		expect(screen.getByRole('status').textContent).toBe('Resources of “Split” changed.');
		expect(ondecided).toHaveBeenCalledTimes(2);
	});

	it('says why Gordon refused it, as an alert', async () => {
		const setResources = vi.fn<SetResources>(async (task) => ({ task, command: 'set-resources', duplicate: false }));
		const outcome = vi.fn<ReadOutcome>(
			async () => ({ state: 'refused', unchanged: false, reason: 'unknown-cores-choice' }) as Outcome
		);
		const { ondecided } = setup(setResources, outcome);
		await chooseBig();
		await elapse(POLL_MS);
		expect(screen.getByRole('alert').textContent).toBe(
			'Gordon refused the resources change for “Split”: unknown-cores-choice.'
		);
		expect(ondecided).toHaveBeenCalledTimes(1);
	});

	it('says why the change could not be sent', async () => {
		const setResources = vi.fn<SetResources>(async () => {
			throw new Error('offline');
		});
		setup(setResources);
		await chooseBig();
		expect(screen.getByRole('alert').textContent).toBe('Could not send the resources change: offline');
	});
});
