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
		proposal('2', { state: 'APPROVED' }),
		proposal('3', { state: 'APPROVED', task: '23' }),
		proposal('4', { state: 'FAILED', outcome: 'not_created', failure: 'store unavailable' }),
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
		expect(rows[3].textContent).toContain('not created: store unavailable');
		await fireEvent.click(within(rows[1]).getByRole('button', { name: 'Reject' }));
		expect(ondecide).toHaveBeenLastCalledWith('reject', ['2']);
	});

	it('marks a standalone task an ask filed, decided as a subtask, and says an approved one waits for its start', async () => {
		const ondecide = vi.fn();
		const subtasks = { proposals: [proposal('1'), proposal('7', { standalone: true })], wake: null };
		render(ProposalsPanel, { subtasks, ondecide });
		const rows = screen.getAllByRole('listitem');
		expect(rows[0].querySelector('.meta')?.textContent).toBe('do · Waits for your go');
		expect(rows[1].querySelector('.meta')?.textContent).toBe('task · do · Waits for your go');
		expect(screen.getByText(/stays in its project's backlog until you start it/)).toBeTruthy();
		await fireEvent.click(within(rows[1]).getByRole('button', { name: 'Approve' }));
		expect(ondecide).toHaveBeenLastCalledWith('approve', ['7']);
	});

	it('says nothing of standalone tasks when there are none', () => {
		render(ProposalsPanel, { subtasks: SUBTASKS, ondecide: vi.fn() });
		expect(screen.queryByText(/stays in its project's backlog/)).toBeNull();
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
});
