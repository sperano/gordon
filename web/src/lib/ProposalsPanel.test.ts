import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import ProposalsPanel from './ProposalsPanel.svelte';
import type { AgentSubtasks, SubtaskProposal } from './subtasks';

function proposal(id: string, over: Partial<SubtaskProposal> = {}): SubtaskProposal {
	return { id, title: `P${id}`, mode: 'DO', state: 'PROPOSED', task: null, blockedBy: [], outcome: null, ...over };
}

const SUBTASKS: AgentSubtasks = {
	proposals: [
		proposal('1'),
		proposal('2', { mode: 'DISCUSS', state: 'APPROVED' }),
		proposal('3', { state: 'APPROVED', task: '23' }),
		proposal('4', { state: 'FAILED', outcome: 'not_created', failure: 'vikunja answered 500' }),
		proposal('5')
	],
	wake: null
};

describe('ProposalsPanel', () => {
	it('decides "all" as the proposals it shows, never an empty list', async () => {
		const ondecide = vi.fn();
		render(ProposalsPanel, { subtasks: SUBTASKS, ondecide });
		await fireEvent.click(screen.getByRole('button', { name: 'Approve all 2' }));
		expect(ondecide).toHaveBeenLastCalledWith('approve', ['1', '5']);
		await fireEvent.click(screen.getByRole('button', { name: 'Reject all 2' }));
		expect(ondecide).toHaveBeenLastCalledWith('reject', ['1', '5']);
	});

	it('offers the no-go on an approved subtask not created yet, and says why one failed', async () => {
		const ondecide = vi.fn();
		render(ProposalsPanel, { subtasks: SUBTASKS, ondecide });
		const rows = screen.getAllByRole('listitem');
		expect(within(rows[1]).getAllByRole('button').map((b) => b.textContent)).toEqual(['Reject']);
		expect(within(rows[2]).queryAllByRole('button')).toEqual([]);
		expect(within(rows[3]).queryAllByRole('button')).toEqual([]);
		expect(rows[3].textContent).toContain('not created: vikunja answered 500');
		await fireEvent.click(within(rows[1]).getByRole('button', { name: 'Reject' }));
		expect(ondecide).toHaveBeenLastCalledWith('reject', ['2']);
	});
});
