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
		proposal('2', { mode: 'PLAN', state: 'APPROVED' }),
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

	it('offers no decision on a subtask closed before the go, and says it is done', () => {
		const subtasks = { proposals: [proposal('1', { task: '21', outcome: 'done' }), proposal('5')], wake: null };
		render(ProposalsPanel, { subtasks, ondecide: vi.fn() });
		const rows = screen.getAllByRole('listitem');
		expect(within(rows[0]).queryAllByRole('button')).toEqual([]);
		expect(rows[0].textContent).toContain('do · done');
		expect(within(rows[1]).getAllByRole('button').map((b) => b.textContent)).toEqual(['Approve', 'Reject']);
		expect(screen.queryByRole('button', { name: /all/ })).toBeNull();
	});

	it('offers no decision on a waiting proposal just decided, and "all" leaves it out', async () => {
		const ondecide = vi.fn();
		const subtasks = {
			proposals: [proposal('1'), proposal('2', { state: 'APPROVED' }), proposal('5'), proposal('6')],
			wake: null
		};
		render(ProposalsPanel, { subtasks, ondecide, decided: new Set(['2', '5']) });
		const rows = screen.getAllByRole('listitem');
		expect(within(rows[0]).getAllByRole('button').map((b) => b.textContent)).toEqual(['Approve', 'Reject']);
		expect(within(rows[1]).getAllByRole('button').map((b) => b.textContent)).toEqual(['Reject']);
		expect(within(rows[2]).queryAllByRole('button')).toEqual([]);
		await fireEvent.click(screen.getByRole('button', { name: 'Approve all 2' }));
		expect(ondecide).toHaveBeenLastCalledWith('approve', ['1', '6']);
	});

	it('offers no decision on an archived task, and says why', () => {
		render(ProposalsPanel, { subtasks: SUBTASKS, ondecide: vi.fn(), archived: true });
		expect(screen.queryAllByRole('button')).toEqual([]);
		expect(screen.getByRole('note').textContent!.replace(/\s+/g, ' ').trim()).toBe(
			'This task is archived (read-only): Gordon refuses a go or no-go on its proposals, so they cannot be decided.'
		);
	});

	it('says nothing of the archive when no proposal waits', () => {
		const decided = { proposals: [proposal('3', { state: 'APPROVED', task: '23' })], wake: null };
		render(ProposalsPanel, { subtasks: decided, ondecide: vi.fn(), archived: true });
		expect(screen.queryByRole('note')).toBeNull();
	});
});
