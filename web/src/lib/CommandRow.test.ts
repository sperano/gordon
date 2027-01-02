import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import CommandRow from './CommandRow.svelte';
import { rowCommands, UNKNOWN_OUTCOME_TEXT, type RowCommandSpec } from './commands';
import type { Tracked } from './outbox.svelte';

function item(over: Partial<Tracked> = {}): Tracked {
	return {
		key: 'k1',
		slot: 'rereview',
		label: 'Re-review',
		text: '',
		state: 'stored',
		duplicate: false,
		send: async () => ({ task: '1', command: 're-review', duplicate: false }),
		outcome: { state: 'waiting' },
		inThread: false,
		...over
	};
}

function setup(commands: RowCommandSpec[], sent: Tracked[] = [], busy: string[] = []) {
	const onsend = vi.fn();
	const onretry = vi.fn();
	render(CommandRow, { commands, sent, busy: new Set(busy), onsend, onretry });
	return { onsend, onretry };
}

const LIVE = [{ family: 'task-implement', state: 'active' }];
const REVIEW = rowCommands('REVIEW', [{ number: 72 }], []);
const RUNNING = rowCommands('RUNNING', [], LIVE);
const BACKLOG = rowCommands('BACKLOG', [], []);

describe('CommandRow', () => {
	it('shows the task\'s agent, or the default agent without one', async () => {
		const props = { commands: [], agents: ['claude-sonnet'], sent: [], busy: new Set<string>(), onsend: vi.fn(), onretry: vi.fn() };
		const { rerender } = render(CommandRow, { ...props, agent: 'gpt-sol' });
		const select = screen.getByRole('combobox', { name: 'Change agent' }) as HTMLSelectElement;
		expect([...select.options].map((o) => o.textContent)).toEqual(['gpt-sol', 'claude-sonnet']);
		expect(select.value).toBe('');
		await rerender({ ...props, agent: null });
		expect([...select.options].map((o) => o.textContent)).toEqual(['default agent', 'claude-sonnet']);
	});

	it('sets the agent picked, then shows the task\'s again', async () => {
		const onagent = vi.fn();
		render(CommandRow, {
			commands: [],
			agents: ['claude-sonnet', 'gpt-sol'],
			agent: 'gpt-sol',
			sent: [],
			busy: new Set<string>(),
			onsend: vi.fn(),
			onretry: vi.fn(),
			onagent
		});
		const select = screen.getByRole('combobox', { name: 'Change agent' }) as HTMLSelectElement;
		await fireEvent.change(select, { target: { value: 'claude-sonnet' } });
		expect(onagent).toHaveBeenCalledWith('claude-sonnet');
		expect(select.value).toBe('');
		expect(select.selectedOptions[0].textContent).toBe('gpt-sol');
	});

	it('sets the mode picked at once, then shows its prompt again', async () => {
		const onmode = vi.fn();
		const ops = { value: 'OPS:AWS', label: 'ops · aws', mode: 'OPS' as const, opsTarget: 'AWS' as const };
		render(CommandRow, {
			commands: [],
			modes: [{ value: 'DO', label: 'do', mode: 'DO' as const, opsTarget: null }, ops],
			sent: [],
			busy: new Set<string>(),
			onsend: vi.fn(),
			onretry: vi.fn(),
			onmode
		});
		const select = screen.getByRole('combobox', { name: 'Change mode' }) as HTMLSelectElement;
		expect([...select.options].map((o) => o.textContent)).toEqual(['Change mode…', 'do', 'ops · aws']);
		await fireEvent.change(select, { target: { value: 'OPS:AWS' } });
		expect(onmode).toHaveBeenCalledWith(ops);
		expect(select.value).toBe('');
	});

	it('moves the task to the project picked at once, asking nothing, then shows its prompt again', async () => {
		const onmove = vi.fn();
		render(CommandRow, {
			commands: [],
			projects: ['dummy', 'sillage'],
			sent: [],
			busy: new Set<string>(),
			onsend: vi.fn(),
			onretry: vi.fn(),
			onmove
		});
		const select = screen.getByRole('combobox', { name: 'Move to project' }) as HTMLSelectElement;
		expect(within(select).getAllByRole('option').map((o) => o.textContent)).toEqual(['Move to…', 'dummy', 'sillage']);
		await fireEvent.change(select, { target: { value: 'sillage' } });
		expect(select.value).toBe('');
		expect(onmove.mock.calls).toEqual([['sillage']]);
		expect(screen.queryByRole('group', { name: 'Confirm' })).toBeNull();
		await fireEvent.change(select, { target: { value: 'dummy' } });
		expect(onmove.mock.calls).toEqual([['sillage'], ['dummy']]);
	});

	it('waits with the move select while a move is on its way', () => {
		render(CommandRow, {
			commands: [],
			projects: ['dummy'],
			sent: [],
			busy: new Set(['moveTask']),
			onsend: vi.fn(),
			onretry: vi.fn(),
		});
		expect((screen.getByRole('combobox', { name: 'Move to project' }) as HTMLSelectElement).disabled).toBe(true);
	});

	it('offers no move select without projects', () => {
		setup(REVIEW);
		expect(screen.queryByRole('combobox', { name: 'Move to project' })).toBeNull();
	});

	it('offers no agent select without agents', () => {
		setup(REVIEW);
		expect(screen.queryByRole('combobox', { name: 'Change agent' })).toBeNull();
	});

	it('offers no mode select without modes', () => {
		setup(REVIEW);
		expect(screen.queryByRole('combobox', { name: 'Change mode' })).toBeNull();
	});

	it('shows only the commands that apply', () => {
		setup(REVIEW);
		const row = screen.getByRole('group', { name: 'No-model commands' });
		expect(within(row).getAllByRole('button').map((b) => b.textContent?.trim())).toEqual([
			'Re-review',
			'Auto merge',
			'Close as done',
			"Close as won't do",
			'Delete'
		]);
	});

	it('organises setup, actions, and closing controls into labelled groups', () => {
		render(CommandRow, {
			commands: BACKLOG,
			agents: ['gpt-sol'],
			agent: 'gpt-sol',
			modes: [{ value: 'DO', label: 'do', mode: 'DO' as const, opsTarget: null }],
			projects: ['dummy'],
			resources: {
				cores: [{ name: 'cores:2', cores: 2, default: true }],
				memory: [{ name: 'memory:8', memory: '8Gi', default: true }],
				current: { cores: '', memory: '' },
				live: false
			},
			sent: [],
			busy: new Set<string>(),
			onsend: vi.fn(),
			onretry: vi.fn()
		});

		const setup = within(screen.getByRole('group', { name: 'Run setup' }));
		expect(setup.getAllByRole('combobox').map((select) => select.getAttribute('aria-label'))).toEqual([
			'Change agent', 'Change mode', 'Change cores', 'Change memory'
		]);
		expect(
			setup.getAllByRole('combobox').map((select) => select.closest('label')?.querySelector('span')?.textContent)
		).toEqual(['Agent', 'Mode', 'Cores', 'Memory']);
		const actions = within(screen.getByRole('group', { name: 'Actions' }));
		const project = actions.getByRole('combobox', { name: 'Move to project' });
		expect(project.closest('label')?.querySelector('span')?.textContent).toBe('Project');
		expect(actions.getAllByRole('button').map((button) => button.textContent?.trim())).toEqual(['Dispatch', 'Auto merge']);
		const closing = within(screen.getByRole('group', { name: 'Finish or stop' }));
		expect(closing.getAllByRole('button').map((button) => button.textContent?.trim())).toEqual([
			'Close as done', "Close as won't do", 'Delete'
		]);
		expect(closing.getByRole('button', { name: 'Close as done' }).classList.contains('danger')).toBe(false);
		expect(closing.getByRole('button', { name: "Close as won't do" }).classList.contains('danger')).toBe(true);
		expect(closing.getByRole('button', { name: 'Delete' }).classList.contains('danger')).toBe(true);
	});

	it('shows only command groups with controls', async () => {
		const props = {
			commands: BACKLOG,
			sent: [],
			busy: new Set<string>(),
			onsend: vi.fn(),
			onretry: vi.fn()
		};
		const { rerender } = render(CommandRow, props);
		expect(screen.queryByRole('group', { name: 'Run setup' })).toBeNull();
		expect(screen.getByRole('group', { name: 'Finish or stop' })).toBeTruthy();

		await rerender({ ...props, commands: [BACKLOG[0]] });
		expect(screen.getByRole('group', { name: 'Actions' })).toBeTruthy();
		expect(screen.queryByRole('group', { name: 'Finish or stop' })).toBeNull();
	});

	it('shows run setup for an accounts-only row', () => {
		render(CommandRow, {
			commands: [],
			accounts: {
				choices: [{ name: 'primary', default: true }],
				current: '',
				live: false
			},
			sent: [],
			busy: new Set<string>(),
			onsend: vi.fn(),
			onretry: vi.fn()
		});

		const setup = within(screen.getByRole('group', { name: 'Run setup' }));
		expect(setup.getByRole('combobox', { name: 'Change account' })).toBeTruthy();
		expect(screen.queryByRole('group', { name: 'Actions' })).toBeNull();
		expect(screen.queryByRole('group', { name: 'Finish or stop' })).toBeNull();
	});

	it('shows nothing with no command and nothing sent', () => {
		setup([]);
		expect(screen.queryByRole('region', { name: 'Commands' })).toBeNull();
	});

	it('shows auto merge off as an unpressed button', () => {
		setup(REVIEW);
		const button = screen.getByRole<HTMLButtonElement>('button', { name: 'Auto merge' });
		expect(button.getAttribute('aria-pressed')).toBe('false');
		expect(button.classList.contains('on')).toBe(false);
		expect(button.disabled).toBe(false);
	});

	it('shows auto merge on as a pressed button that turns it off in one click', async () => {
		const { onsend } = setup(rowCommands('REVIEW', [{ number: 72 }], [], false, false, true));
		const button = screen.getByRole<HTMLButtonElement>('button', { name: 'Auto merge on' });
		expect(button.getAttribute('aria-pressed')).toBe('true');
		expect(button.classList.contains('on')).toBe(true);
		expect(button.title).toBe(
			'Auto merge is on: the pull request is merged once its checks and reviews pass. Click to turn it off'
		);
		expect(button.disabled).toBe(false);
		await fireEvent.click(button);
		expect(onsend.mock.calls.map(([spec]) => spec.command)).toEqual(['cancelMergeWhenGreen']);
		expect(screen.queryByRole('group', { name: 'Confirm' })).toBeNull();
	});

	it('holds auto merge on while its cancel is on its way', () => {
		setup(rowCommands('REVIEW', [{ number: 72 }], [], false, false, true), [], ['cancelMergeWhenGreen']);
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Auto merge on' }).disabled).toBe(true);
	});

	it('marks no other command as a toggle', () => {
		setup(REVIEW);
		expect(screen.getByRole('button', { name: 'Re-review' }).hasAttribute('aria-pressed')).toBe(false);
	});

	it('sends a re-review and an auto merge in one click', async () => {
		const { onsend } = setup(REVIEW);
		await fireEvent.click(screen.getByRole('button', { name: 'Re-review' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Auto merge' }));
		expect(onsend.mock.calls.map(([spec]) => spec.command)).toEqual(['rereview', 'mergeWhenGreen']);
		expect(screen.queryByRole('group', { name: 'Confirm' })).toBeNull();
	});

	it('shows Dispatch as the primary button, the others plain', () => {
		setup(BACKLOG);
		const row = within(screen.getByRole('group', { name: 'No-model commands' }));
		expect(row.getAllByRole('button').map((b) => [b.textContent?.trim(), b.classList.contains('primary')])).toEqual([
			['Dispatch', true],
			['Auto merge', false],
			['Close as done', false],
			["Close as won't do", false],
			['Delete', false]
		]);
	});

	it('sends startTask at once, with no confirmation', async () => {
		const { onsend } = setup(BACKLOG);
		await fireEvent.click(screen.getByRole('button', { name: 'Dispatch' }));
		expect(onsend.mock.calls.map(([spec]) => spec.command)).toEqual(['startTask']);
		expect(screen.queryByRole('group', { name: 'Confirm' })).toBeNull();
	});

	it('holds Dispatch while a start is on its way', () => {
		setup(BACKLOG, [], ['startTask']);
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Dispatch' }).disabled).toBe(true);
	});

	it.each([
		['Close as done', 'completeTask', 'Close this task as done? Its runs are cancelled.'],
		["Close as won't do", 'closeTask', "Close this task as won't do? Its runs are cancelled."],
		['Cancel', 'cancelTask', "Cancel this task's run? Its work so far stays on the branch."],
		[
			'Delete',
			'deleteTask',
			"Delete this task? Its runs are cancelled, its pull request closed, and it is closed as won't do and left out of the board, the list and the inbox."
		]
	])('asks before %s, and sends once confirmed', async (label, command, question) => {
		const { onsend } = setup(RUNNING);
		await fireEvent.click(screen.getByRole('button', { name: label }));
		expect(onsend).not.toHaveBeenCalled();
		const confirm = screen.getByRole('group', { name: 'Confirm' });
		expect(within(confirm).getByRole('alert').textContent).toBe(question);
		await fireEvent.click(within(confirm).getByRole('button', { name: label }));
		expect(onsend.mock.calls.map(([spec]) => spec.command)).toEqual([command]);
		expect(screen.queryByRole('group', { name: 'Confirm' })).toBeNull();
	});

	it.each([
		['Close as done', 'completeTask'],
		["Close as won't do", 'closeTask']
	])('sends %s at once when no run is live', async (label, command) => {
		const { onsend } = setup(BACKLOG);
		await fireEvent.click(screen.getByRole('button', { name: label }));
		expect(onsend.mock.calls.map(([spec]) => spec.command)).toEqual([command]);
		expect(screen.queryByRole('group', { name: 'Confirm' })).toBeNull();
	});

	it('sends nothing when the confirmation is declined', async () => {
		const { onsend } = setup(RUNNING);
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Keep as is' }));
		expect(onsend).not.toHaveBeenCalled();
		expect(screen.queryByRole('group', { name: 'Confirm' })).toBeNull();
	});

	it('holds the button of a command still on its way', () => {
		setup(REVIEW, [item()], ['rereview']);
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Re-review' }).disabled).toBe(true);
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Auto merge' }).disabled).toBe(false);
	});

	it("shows each command's result: sending, waiting, done, refused, unchanged", () => {
		setup(REVIEW, [
			item({ key: 'a', state: 'sending' }),
			item({ key: 'b' }),
			item({ key: 'c', outcome: { state: 'recorded' } }),
			item({ key: 'd', outcome: { state: 'refused', unchanged: false, reason: 'no-open-pull-request' } }),
			item({ key: 'e', label: 'Auto merge', outcome: { state: 'refused', unchanged: true, reason: 'auto-merge-set' } })
		]);
		const rows = within(screen.getByRole('list', { name: 'Commands sent' })).getAllByRole('listitem');
		expect(rows.map((r) => r.querySelector('.chip')?.textContent)).toEqual([
			'sending…',
			'sent · waiting for Gordon to decide',
			'done',
			'refused: no-open-pull-request',
			'changed nothing: auto-merge-set'
		]);
		expect(rows[3].querySelector('.chip')?.getAttribute('role')).toBe('alert');
	});

	it("reads a plan command's refusal in its own words, and another command's reason as Gordon gave it", () => {
		setup(REVIEW, [
			item({ key: 'a', slot: 'approvePlan', label: 'Approve plan v1', outcome: { state: 'refused', unchanged: false, reason: 'plan-changed' } }),
			item({ key: 'b', slot: 'approvePlan', label: 'Approve plan v2', outcome: { state: 'refused', unchanged: true, reason: 'plan-approved' } }),
			item({ key: 'c', slot: 'keepPlan', label: 'Keep plan for later', outcome: { state: 'refused', unchanged: false, reason: 'in-progress' } }),
			item({ key: 'd', outcome: { state: 'refused', unchanged: false, reason: 'in-progress' } })
		]);
		const rows = within(screen.getByRole('list', { name: 'Commands sent' })).getAllByRole('listitem');
		expect(rows.map((r) => r.querySelector('.chip')?.textContent)).toEqual([
			'Plan changed; review the latest version.',
			'Already approved: this revision of the plan was approved before.',
			'In progress: the task has started, so its plan can no longer be approved.',
			'refused: in-progress'
		]);
	});

	it('offers a command Gordon did not store again, and no Dismiss on any result', async () => {
		const { onretry } = setup(REVIEW, [
			item({ key: 'a', state: 'failed', error: 'database unavailable' }),
			item({ key: 'b', outcome: { state: 'recorded' } })
		]);
		const rows = within(screen.getByRole('list', { name: 'Commands sent' })).getAllByRole('listitem');
		expect(within(rows[0]).getByRole('alert').textContent).toBe('not sent: database unavailable');
		await fireEvent.click(within(rows[0]).getByRole('button', { name: 'Retry' }));
		expect(onretry.mock.calls).toEqual([['a']]);
		expect(rows.map((r) => within(r).queryAllByRole('button').map((b) => b.textContent))).toEqual([['Retry'], []]);
	});

	it('shows a command Gordon gave up on, with why', async () => {
		setup(REVIEW, [item({ outcome: { state: 'failed', reason: 'state-unavailable: down' } })]);
		const row = within(screen.getByRole('list', { name: 'Commands sent' })).getByRole('listitem');
		expect(within(row).getByRole('alert').textContent).toBe('failed: state-unavailable: down');
		expect(row.querySelector('.chip')?.classList.contains('danger')).toBe(true);
		expect(within(row).queryAllByRole('button')).toEqual([]);
	});

	it('shows a command Gordon gave no answer for as unknown, not as a failure', async () => {
		setup(REVIEW, [item({ outcome: { state: 'unknown' } })]);
		const row = within(screen.getByRole('list', { name: 'Commands sent' })).getByRole('listitem');
		expect(within(row).getByRole('status').textContent).toBe(UNKNOWN_OUTCOME_TEXT);
		expect(within(row).queryByRole('alert')).toBeNull();
		expect(row.querySelector('.chip')?.classList.contains('danger')).toBe(false);
		expect(within(row).queryAllByRole('button')).toEqual([]);
	});

	it('keeps the results of a task no command applies to any more', () => {
		setup([], [item({ label: "Close as won't do", outcome: { state: 'recorded' } })]);
		expect(screen.queryByRole('group', { name: 'No-model commands' })).toBeNull();
		expect(screen.getByRole('list', { name: 'Commands sent' })).toBeTruthy();
	});
});
