import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import CommandRow from './CommandRow.svelte';
import { moveTargets, rowCommands, UNKNOWN_OUTCOME_TEXT, type MoveSpec, type RowCommandSpec } from './commands';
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

function setup(commands: RowCommandSpec[], sent: Tracked[] = [], busy: string[] = [], moves: MoveSpec[] = []) {
	const onsend = vi.fn();
	const onretry = vi.fn();
	const ondismiss = vi.fn();
	render(CommandRow, { commands, moves, sent, busy: new Set(busy), onsend, onretry, ondismiss });
	return { onsend, onretry, ondismiss };
}

const REVIEW = rowCommands('REVIEW', [{ number: 72 }]);
const RUNNING = rowCommands('RUNNING', []);

describe('CommandRow', () => {
	it('sets the agent picked, then shows its prompt again', async () => {
		const onagent = vi.fn();
		render(CommandRow, {
			commands: [],
			agents: ['claude-sonnet', 'gpt-sol'],
			sent: [],
			busy: new Set<string>(),
			onsend: vi.fn(),
			onretry: vi.fn(),
			ondismiss: vi.fn(),
			onagent
		});
		const select = screen.getByRole('combobox', { name: 'Change agent' }) as HTMLSelectElement;
		await fireEvent.change(select, { target: { value: 'claude-sonnet' } });
		expect(onagent).toHaveBeenCalledWith('claude-sonnet');
		expect(select.value).toBe('');
	});

	it('offers no agent select without agents', () => {
		setup(REVIEW);
		expect(screen.queryByRole('combobox', { name: 'Change agent' })).toBeNull();
	});

	it('shows only the commands that apply', () => {
		setup(REVIEW);
		const row = screen.getByRole('group', { name: 'No-model commands' });
		expect(within(row).getAllByRole('button').map((b) => b.textContent?.trim())).toEqual([
			'Re-review',
			'Merge when green',
			"Close as won't do"
		]);
	});

	it('shows nothing with no command and nothing sent', () => {
		setup([]);
		expect(screen.queryByRole('region', { name: 'Commands' })).toBeNull();
	});

	it('sends a re-review and a merge when green in one click', async () => {
		const { onsend } = setup(REVIEW);
		await fireEvent.click(screen.getByRole('button', { name: 'Re-review' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Merge when green' }));
		expect(onsend.mock.calls.map(([spec]) => spec.command)).toEqual(['rereview', 'mergeWhenGreen']);
		expect(screen.queryByRole('group', { name: 'Confirm' })).toBeNull();
	});

	it.each([
		["Close as won't do", 'closeTask', "Close this task as won't do? Its runs are cancelled."],
		['Cancel', 'cancelTask', "Cancel this task's run? Its work so far stays on the branch."]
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
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Merge when green' }).disabled).toBe(false);
	});

	it("shows each command's result: sending, waiting, done, refused, unchanged", () => {
		setup(REVIEW, [
			item({ key: 'a', state: 'sending' }),
			item({ key: 'b' }),
			item({ key: 'c', outcome: { state: 'recorded' } }),
			item({ key: 'd', outcome: { state: 'refused', unchanged: false, reason: 'no-open-pull-request' } }),
			item({ key: 'e', label: 'Merge when green', outcome: { state: 'refused', unchanged: true, reason: 'auto-merge-set' } })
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

	it('offers a command Gordon did not store again, and dismisses a result', async () => {
		const { onretry, ondismiss } = setup(REVIEW, [
			item({ key: 'a', state: 'failed', error: 'database unavailable' }),
			item({ key: 'b', outcome: { state: 'recorded' } })
		]);
		const rows = within(screen.getByRole('list', { name: 'Commands sent' })).getAllByRole('listitem');
		expect(within(rows[0]).getByRole('alert').textContent).toBe('not sent: database unavailable');
		await fireEvent.click(within(rows[0]).getByRole('button', { name: 'Retry' }));
		await fireEvent.click(within(rows[1]).getByRole('button', { name: 'Dismiss' }));
		expect(onretry.mock.calls).toEqual([['a']]);
		expect(ondismiss.mock.calls).toEqual([['b']]);
	});

	it('shows a command Gordon gave up on, with why, and dismisses it', async () => {
		const { ondismiss } = setup(REVIEW, [item({ outcome: { state: 'failed', reason: 'state-unavailable: down' } })]);
		const row = within(screen.getByRole('list', { name: 'Commands sent' })).getByRole('listitem');
		expect(within(row).getByRole('alert').textContent).toBe('failed: state-unavailable: down');
		expect(row.querySelector('.chip')?.classList.contains('danger')).toBe(true);
		await fireEvent.click(within(row).getByRole('button', { name: 'Dismiss' }));
		expect(ondismiss.mock.calls).toEqual([['k1']]);
	});

	it('shows a command Gordon gave no answer for as unknown, not as a failure, and dismisses it', async () => {
		const { ondismiss } = setup(REVIEW, [item({ outcome: { state: 'unknown' } })]);
		const row = within(screen.getByRole('list', { name: 'Commands sent' })).getByRole('listitem');
		expect(within(row).getByRole('status').textContent).toBe(UNKNOWN_OUTCOME_TEXT);
		expect(within(row).queryByRole('alert')).toBeNull();
		expect(row.querySelector('.chip')?.classList.contains('danger')).toBe(false);
		await fireEvent.click(within(row).getByRole('button', { name: 'Dismiss' }));
		expect(ondismiss.mock.calls).toEqual([['k1']]);
	});

	it('keeps the results of a task no command applies to any more', () => {
		setup([], [item({ label: "Close as won't do", outcome: { state: 'recorded' } })]);
		expect(screen.queryByRole('group', { name: 'No-model commands' })).toBeNull();
		expect(screen.getByRole('list', { name: 'Commands sent' })).toBeTruthy();
	});

	describe('move select', () => {
		const BACKLOG = moveTargets('BACKLOG', false);
		const select = () => screen.getByRole<HTMLSelectElement>('combobox', { name: 'Move to' });

		it('offers the columns the task can be moved to, after its prompt', () => {
			setup([], [], [], BACKLOG);
			expect(Array.from(select().options).map((o) => [o.value, o.textContent?.trim()])).toEqual([
				['', 'Move to…'],
				['RUNNING', 'Running: start'],
				['DONE', "Done: close as won't do"]
			]);
			expect(select().value).toBe('');
		});

		it('shows no select with no move', () => {
			setup(REVIEW);
			expect(screen.queryByRole('combobox', { name: 'Move to' })).toBeNull();
		});

		it.each([
			['RUNNING', 'startTask', "Start this task's agent?", 'Running: start'],
			['DONE', 'closeTask', "Close this task as won't do? Its runs are cancelled.", "Done: close as won't do"]
		])('asks before a move to %s, sends its command once confirmed, and shows its prompt again', async (to, command, question, label) => {
			const { onsend } = setup([], [], [], BACKLOG);
			await fireEvent.change(select(), { target: { value: to } });
			expect(onsend).not.toHaveBeenCalled();
			expect(select().value).toBe('');
			const confirm = screen.getByRole('group', { name: 'Confirm' });
			expect(within(confirm).getByRole('alert').textContent).toBe(question);
			await fireEvent.click(within(confirm).getByRole('button', { name: label }));
			expect(onsend.mock.calls.map(([spec]) => spec.command)).toEqual([command]);
		});

		it('holds the move of a command still on its way', () => {
			setup([], [], ['startTask'], BACKLOG);
			const options = Array.from(select().options);
			expect(options.map((o) => o.disabled)).toEqual([true, true, false]);
		});
	});
});
