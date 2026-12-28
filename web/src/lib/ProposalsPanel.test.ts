import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import ProposalsPanel from './ProposalsPanel.svelte';
import { MAX_PROPOSALS_PER_DECISION, type AgentSubtasks, type SubtaskProposal } from './subtasks';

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

	it('decides "all" in one decision of exactly the most one names', async () => {
		const ondecide = vi.fn();
		const ids = Array.from({ length: MAX_PROPOSALS_PER_DECISION }, (_, i) => String(i + 1));
		render(ProposalsPanel, { subtasks: { proposals: ids.map((id) => proposal(id)), wake: null }, ondecide });
		await fireEvent.click(screen.getByRole('button', { name: 'Approve all 64' }));
		expect(ondecide).toHaveBeenLastCalledWith('approve', ids);
		await fireEvent.click(screen.getByRole('button', { name: 'Approve all and start' }));
		expect(ondecide).toHaveBeenLastCalledWith('start', ids);
		expect(screen.queryByText(/decided in batches/)).toBeNull();
	});

	it('decides past the most one decision names in batches, and offers no start until they fit', async () => {
		const ondecide = vi.fn();
		const ids = Array.from({ length: MAX_PROPOSALS_PER_DECISION + 2 }, (_, i) => String(i + 1));
		const proposals = [proposal('0', { state: 'APPROVED', task: '20' }), ...ids.map((id) => proposal(id))];
		render(ProposalsPanel, { subtasks: { proposals, wake: null }, ondecide, decided: new Set(['66']) });
		expect(screen.queryByRole('button', { name: 'Approve all and start' })).toBeNull();
		await fireEvent.click(screen.getByRole('button', { name: 'Approve next 64 of 65' }));
		expect(ondecide).toHaveBeenLastCalledWith('approve', ids.slice(0, 64));
		await fireEvent.click(screen.getByRole('button', { name: 'Reject next 64 of 65' }));
		expect(ondecide).toHaveBeenLastCalledWith('reject', ids.slice(0, 64));
		expect(screen.getByText(/One decision names at most 64 proposals, so they are decided in batches/)).toBeTruthy();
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
		expect(within(rows[0]).getAllByRole('button').map((b) => b.textContent?.trim())).toEqual(['Approve subtask', 'Reject']);
		expect(within(rows[1]).getAllByRole('button').map((b) => b.textContent?.trim())).toEqual(['Approve task', 'Reject']);
		await fireEvent.click(within(rows[1]).getByRole('button', { name: 'Approve task' }));
		expect(ondecide).toHaveBeenLastCalledWith('approve', ['7']);
	});

	it('offers no approve all and start when only tasks an ask filed wait, whose go starts nothing', () => {
		const subtasks = { proposals: [proposal('7', { standalone: true }), proposal('8', { standalone: true })], wake: null };
		render(ProposalsPanel, { subtasks, ondecide: vi.fn() });
		expect(screen.getAllByRole('button', { name: /all/ }).map((b) => b.textContent)).toEqual(['Approve all 2', 'Reject all 2']);
		expect(screen.getByText(/so its go starts nothing/)).toBeTruthy();
	});

	it('offers no bulk button for a single task an ask filed', () => {
		const subtasks = { proposals: [proposal('7', { standalone: true })], wake: null };
		render(ProposalsPanel, { subtasks, ondecide: vi.fn() });
		expect(screen.queryAllByRole('button', { name: /all/ })).toEqual([]);
	});

	it('offers approve all and start once a subtask waits beside a task an ask filed', async () => {
		const ondecide = vi.fn();
		const subtasks = { proposals: [proposal('1'), proposal('7', { standalone: true })], wake: null };
		render(ProposalsPanel, { subtasks, ondecide });
		await fireEvent.click(screen.getByRole('button', { name: 'Approve all and start' }));
		expect(ondecide).toHaveBeenCalledExactlyOnceWith('start', ['1', '7']);
	});

	it('offers no start while the task plan waits for its decision, and says only the plan button approves it', () => {
		render(ProposalsPanel, { subtasks: SUBTASKS, ondecide: vi.fn(), planPending: true });
		expect(screen.queryByRole('button', { name: 'Approve all and start' })).toBeNull();
		expect(screen.getAllByRole('button', { name: /all/ }).map((b) => b.textContent)).toEqual(['Approve all 2', 'Reject all 2']);
		expect(document.querySelector('p.hint:not(.batched)')?.textContent?.replace(/\s+/g, ' ').trim()).toMatch(
			/^This task's plan waits for your decision above: only Approve plan and start approves it\. The buttons here decide these proposals, never the plan\. /
		);
	});

	it('says nothing of the plan when none waits', () => {
		render(ProposalsPanel, { subtasks: SUBTASKS, ondecide: vi.fn() });
		expect(screen.queryByText(/plan waits for your decision/)).toBeNull();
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
		expect(within(rows[1]).getAllByRole('button').map((b) => b.textContent)).toEqual(['Approve subtask', 'Reject']);
		expect(screen.getAllByRole('button', { name: /all/ }).map((b) => b.textContent)).toEqual(['Approve all and start']);
	});

	it('approves all and starts the chain in one decision on the proposals it shows', async () => {
		const ondecide = vi.fn();
		render(ProposalsPanel, { subtasks: SUBTASKS, ondecide, decided: new Set(['5']) });
		await fireEvent.click(screen.getByRole('button', { name: 'Approve all and start' }));
		expect(ondecide).toHaveBeenCalledExactlyOnceWith('start', ['1']);
	});

	it('offers no approve all and start with no proposal waiting', () => {
		const subtasks = { proposals: [proposal('2', { state: 'APPROVED', task: '22' })], wake: null };
		render(ProposalsPanel, { subtasks, ondecide: vi.fn() });
		expect(screen.queryByRole('button', { name: 'Approve all and start' })).toBeNull();
	});

	it('offers no approve all and start on a task whose chain cannot start', () => {
		render(ProposalsPanel, { subtasks: SUBTASKS, ondecide: vi.fn(), startable: false });
		expect(screen.getAllByRole('button', { name: /all/ }).map((b) => b.textContent)).toEqual([
			'Approve all 2',
			'Reject all 2'
		]);
	});

	it('waits with approve all and start while a decision is under way', () => {
		render(ProposalsPanel, { subtasks: SUBTASKS, ondecide: vi.fn(), busy: true });
		for (const button of screen.getAllByRole('button')) {
			expect(button).toHaveProperty('disabled', true);
		}
	});

	it('offers no decision on a waiting proposal just decided, and "all" leaves it out', async () => {
		const ondecide = vi.fn();
		const subtasks = {
			proposals: [proposal('1'), proposal('2', { state: 'APPROVED' }), proposal('5'), proposal('6')],
			wake: null
		};
		render(ProposalsPanel, { subtasks, ondecide, decided: new Set(['2', '5']) });
		const rows = screen.getAllByRole('listitem');
		expect(within(rows[0]).getAllByRole('button').map((b) => b.textContent)).toEqual(['Approve subtask', 'Reject']);
		expect(within(rows[1]).getAllByRole('button').map((b) => b.textContent)).toEqual(['Reject']);
		expect(within(rows[2]).queryAllByRole('button')).toEqual([]);
		await fireEvent.click(screen.getByRole('button', { name: 'Approve all 2' }));
		expect(ondecide).toHaveBeenLastCalledWith('approve', ['1', '6']);
	});
});

describe('ProposalsPanel resources', () => {
	const cores = [
		{ name: 'small', cores: 1, default: false },
		{ name: 'big', cores: 8, default: true }
	];
	const memory = [
		{ name: 'lo', memory: '4Gi', default: true },
		{ name: 'hi', memory: '16Gi', default: false }
	];
	const subtasks: AgentSubtasks = {
		proposals: [
			proposal('1', { task: '21', cores: 'small', memory: 'hi' }),
			proposal('2', { cores: 'small' }),
			proposal('3', { state: 'APPROVED', task: '23', memory: 'hi' })
		],
		wake: null
	};

	it('names each proposal’s choices by value, the default where it has none', () => {
		render(ProposalsPanel, { subtasks, ondecide: vi.fn(), coreChoices: cores, memoryChoices: memory });
		const rows = screen.getAllByRole('listitem');
		expect(within(rows[0]).getByText('1 core').textContent).toBe('1 core');
		expect(within(rows[0]).getByText('16Gi').textContent).toBe('16Gi');
		expect(within(rows[1]).getByText('4Gi').textContent).toBe('4Gi');
		expect(within(rows[1]).getByText('1 core').textContent).toBe('1 core');
		expect(within(rows[2]).getByText('8 cores').textContent).toBe('8 cores');
		expect(within(rows[2]).getByText('16Gi').textContent).toBe('16Gi');
		expect(screen.queryByRole('combobox')).toBeNull();
	});

	it('offers the selects only on a waiting proposal whose task exists, and sends its task’s whole choice', async () => {
		const onresources = vi.fn();
		render(ProposalsPanel, { subtasks, ondecide: vi.fn(), coreChoices: cores, memoryChoices: memory, onresources });
		const rows = screen.getAllByRole('listitem');
		expect(within(rows[1]).queryAllByRole('combobox')).toEqual([]);
		expect(within(rows[2]).queryAllByRole('combobox')).toEqual([]);
		const select = within(rows[0]).getByRole('combobox', { name: 'Change cores' });
		const options = within(select).getAllByRole('option').map((o) => o.textContent);
		expect(options).toEqual(['1 core', 'default (8 cores)', '8 cores']);
		await fireEvent.change(select, { target: { value: '1' } });
		expect(onresources).toHaveBeenCalledExactlyOnceWith('21', { cores: 'big', memory: 'hi' });
	});

	it('disables the selects while a change is under way', () => {
		render(ProposalsPanel, {
			subtasks,
			ondecide: vi.fn(),
			coreChoices: cores,
			memoryChoices: memory,
			onresources: vi.fn(),
			resourcesBusy: true
		});
		expect(screen.getByRole('combobox', { name: 'Change cores' })).toHaveProperty('disabled', true);
		expect(screen.getByRole('combobox', { name: 'Change memory' })).toHaveProperty('disabled', true);
	});

	it('shows the choices without selects when none is configured', () => {
		render(ProposalsPanel, { subtasks, ondecide: vi.fn(), onresources: vi.fn() });
		const rows = screen.getAllByRole('listitem');
		expect(screen.queryByRole('combobox')).toBeNull();
		expect(within(rows[0]).getByText('small').textContent).toBe('small');
		expect(within(rows[0]).getByText('hi').textContent).toBe('hi');
		expect(within(rows[0]).getByText('Cores').parentElement).toBe(within(rows[0]).getByText('small').parentElement);
		expect(within(rows[0]).getByText('Memory').parentElement).toBe(within(rows[0]).getByText('hi').parentElement);
	});
});

describe('ProposalsPanel layout content', () => {
	it('counts only proposals still offering approval and updates after a decision', async () => {
		const { rerender } = render(ProposalsPanel, { subtasks: SUBTASKS, ondecide: vi.fn() });
		expect(screen.getByText('2 awaiting approval')).toBeTruthy();
		await rerender({ decided: new Set(['1']) });
		expect(screen.getByText('1 awaiting approval')).toBeTruthy();
		await rerender({ decided: new Set(['1', '5']) });
		expect(screen.getByText('0 awaiting approval')).toBeTruthy();
		expect(screen.queryByRole('button', { name: 'Approve all and start' })).toBeNull();
	});

	it('keeps linked titles, multiple dependency names and missing dependency IDs with their proposal', () => {
		const subtasks = {
			proposals: [proposal('1', { task: '21' }), proposal('2', { blockedBy: ['1', 'missing'] })],
			wake: { id: 'wake', members: ['1'] }
		};
		render(ProposalsPanel, { subtasks, ondecide: vi.fn() });
		expect(screen.getByRole('link', { name: 'P1' }).getAttribute('href')).toBe('/tasks/21');
		const rows = screen.getAllByRole('listitem');
		expect(within(rows[1]).getByText('after “P1”, “missing”')).toBeTruthy();
		expect(screen.getByRole('status').textContent).toBe('The agent waits for “P1”: its next run starts once they are settled.');
	});

	it('keeps settled wake text and rejected outcomes without approval controls', () => {
		const subtasks = {
			proposals: [proposal('1', { state: 'REJECTED', outcome: 'wont_do' })],
			wake: { id: 'wake', members: ['1'] }
		};
		render(ProposalsPanel, { subtasks, ondecide: vi.fn() });
		expect(screen.getByText('wont do')).toBeTruthy();
		expect(screen.getByRole('status').textContent).toBe('The agent is woken now: every subtask it waits for is settled.');
		expect(screen.queryAllByRole('button')).toEqual([]);
	});
});

describe('ProposalsPanel agent', () => {
	const agents = ['claude-opus', 'gpt-astra'];
	const subtasks: AgentSubtasks = {
		proposals: [
			proposal('1', { task: '21', agent: 'claude-opus' }),
			proposal('2', { task: '22' }),
			proposal('3', { state: 'APPROVED', task: '23', agent: 'gpt-astra' }),
			proposal('4')
		],
		wake: null
	};

	it('names a task’s agent without a select when it cannot be changed here', () => {
		render(ProposalsPanel, { subtasks, ondecide: vi.fn(), agents });
		const rows = screen.getAllByRole('listitem');
		expect(screen.queryByRole('combobox')).toBeNull();
		expect(rows[0].querySelector('.agent')?.textContent).toBe('agent claude-opus');
		expect(rows[1].querySelector('.agent')).toBeNull();
		expect(rows[2].querySelector('.agent')?.textContent).toBe('agent gpt-astra');
		expect(rows[3].querySelector('.agent')).toBeNull();
	});

	it('offers the agent select only on a waiting proposal whose task exists, and sends the pick to its task', async () => {
		const onagent = vi.fn();
		render(ProposalsPanel, { subtasks, ondecide: vi.fn(), agents, onagent });
		const rows = screen.getAllByRole('listitem');
		expect(within(rows[2]).queryAllByRole('combobox')).toEqual([]);
		expect(within(rows[3]).queryAllByRole('combobox')).toEqual([]);
		const own = within(rows[0]).getByRole('combobox', { name: 'Change agent' });
		expect(within(own).getAllByRole('option').map((o) => o.textContent)).toEqual(['claude-opus', 'gpt-astra']);
		const none = within(rows[1]).getByRole('combobox', { name: 'Change agent' });
		expect(within(none).getAllByRole('option').map((o) => o.textContent)).toEqual([
			'default agent',
			'claude-opus',
			'gpt-astra'
		]);
		await fireEvent.change(own, { target: { value: 'gpt-astra' } });
		expect(onagent).toHaveBeenCalledExactlyOnceWith('21', 'gpt-astra');
		expect((own as HTMLSelectElement).value).toBe('');
	});

	it('offers no select when the task’s agent is the only one', () => {
		const one = { proposals: [proposal('1', { task: '21', agent: 'claude-opus' })], wake: null };
		render(ProposalsPanel, { subtasks: one, ondecide: vi.fn(), agents: ['claude-opus'], onagent: vi.fn() });
		expect(screen.queryByRole('combobox')).toBeNull();
		expect(screen.getByText('agent claude-opus')).toBeTruthy();
	});

	it('disables the agent select while a change is under way', () => {
		render(ProposalsPanel, { subtasks, ondecide: vi.fn(), agents, onagent: vi.fn(), resourcesBusy: true });
		for (const select of screen.getAllByRole('combobox', { name: 'Change agent' })) {
			expect(select).toHaveProperty('disabled', true);
		}
	});
});
