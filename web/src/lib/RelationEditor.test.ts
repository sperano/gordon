// The header's relation editor on its own: what each control hands to its
// callbacks, what it lists, and what it shows of the changes it is given.
import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { RelationTask } from './newtask';
import RelationEditor, { type RelationEdits } from './RelationEditor.svelte';
import type { ShownChange } from './RelationChanges.svelte';
import type { ChangeState, RelationChange } from './relations';
import type { Tracked } from './outbox.svelte';
import { SEARCH_DEBOUNCE_MS } from './newtask';
import type { Outcome } from './commands';
import type { Relations } from './thread';
import { related } from './thread.fixture';

const TASK = '1';

const NONE: Relations = { parents: [], subtasks: [], blockedBy: [], blocking: [], related: [] };

const ALL: Relations = {
	parents: [related('2', 'Parent task', 'RUNNING')],
	subtasks: [related('3', 'Child task'), related('7', 'Second child')],
	blockedBy: [related('4', 'Blocker task')],
	blocking: [related('5', 'Held task')],
	related: [related('6', 'Cousin task', 'DONE')]
};

const FOUND: RelationTask = { id: '13', project: 'gordon', title: 'Retry the upload', status: 'BACKLOG' };

/** A change as the page hands it: the item Gordon's outbox holds and the state it reached. */
function shown(
	key: string,
	change: RelationChange,
	state: ChangeState,
	over: { error?: string; outcome?: Outcome } = {}
): ShownChange {
	const item: Tracked = {
		key,
		slot: `relation:${change.kind}:${change.other}`,
		label: '',
		text: '',
		state: state === 'sending' ? 'sending' : state === 'failed' ? 'failed' : 'stored',
		error: over.error,
		duplicate: false,
		send: async () => ({ task: TASK, command: 'set-relation', duplicate: false }),
		outcome: over.outcome ?? { state: 'waiting' },
		inThread: false
	};
	return { item, change, state };
}

function setup(relations: Relations = NONE, changes: ShownChange[] = [], search = vi.fn(async (_q: string) => [FOUND])) {
	const edits = {
		changes,
		search,
		onset: vi.fn<RelationEdits['onset']>(),
		onretry: vi.fn<RelationEdits['onretry']>(),
		ondismiss: vi.fn<RelationEdits['ondismiss']>()
	};
	const view = render(RelationEditor, { task: TASK, relations, edits });
	return { edits, search, ...view };
}

/** Lets the search debounce, and ms more, pass on the fake clock. */
async function settle(ms = 0) {
	await act(() => vi.advanceTimersByTimeAsync(ms + SEARCH_DEBOUNCE_MS));
}

beforeEach(() => {
	vi.useFakeTimers();
});

afterEach(() => {
	vi.useRealTimers();
});

const region = () => within(screen.getByRole('region', { name: 'Relations' }));

/** Types text in the open adder and picks its first match with Enter. */
async function pick(text: string) {
	const box = region().getByRole('searchbox', { name: 'Task to relate' });
	await fireEvent.input(box, { target: { value: text } });
	await settle();
	await fireEvent.keyDown(box, { key: 'Enter' });
	await settle();
}

describe('RelationEditor', () => {
	it('lists each group in order with its tasks as links to their threads', () => {
		setup(ALL);
		const dts = [...document.querySelectorAll('dt')].map((d) => d.textContent);
		expect(dts).toEqual(['parent', 'subtasks', 'blocked by', 'blocking', 'related']);
		expect(region().getAllByRole('link').map((a) => [a.textContent, a.getAttribute('href')])).toEqual([
			['Parent task', '/tasks/2'],
			['Child task', '/tasks/3'],
			['Second child', '/tasks/7'],
			['Blocker task', '/tasks/4'],
			['Held task', '/tasks/5'],
			['Cousin task', '/tasks/6']
		]);
	});

	it('leaves out the groups with no task', () => {
		setup({ ...NONE, blocking: [related('5', 'Held task')] });
		expect([...document.querySelectorAll('dt')].map((d) => d.textContent)).toEqual(['blocking']);
	});

	it('draws no list when there is no relation', () => {
		setup();
		expect(document.querySelector('dl')).toBeNull();
	});

	it('is read-only without edits: no remove, no relate button, no changes', () => {
		render(RelationEditor, { task: TASK, relations: ALL });
		expect(region().getAllByRole('link')).toHaveLength(6);
		expect(region().queryByRole('button')).toBeNull();
		expect(region().queryByRole('list', { name: 'Relation changes' })).toBeNull();
	});

	it('removes a relation with its kind, the other task’s id and title', async () => {
		const { edits } = setup(ALL);
		await fireEvent.click(region().getByRole('button', { name: 'Remove blocked by #4 Blocker task' }));
		expect(edits.onset).toHaveBeenCalledTimes(1);
		expect(edits.onset).toHaveBeenCalledWith({ kind: 'BLOCKED_BY', other: '4', title: 'Blocker task', remove: true });
		await fireEvent.click(region().getByRole('button', { name: 'Remove subtask #7 Second child' }));
		expect(edits.onset).toHaveBeenLastCalledWith({ kind: 'SUBTASK', other: '7', title: 'Second child', remove: true });
	});

	it('titles each remove button with its relation', () => {
		setup(ALL);
		expect(region().getByRole('button', { name: 'Remove parent #2 Parent task' }).getAttribute('title')).toBe(
			'Remove this parent relation'
		);
	});

	it('disables the remove button of a relation whose change is in flight, and only that one', () => {
		const change = (kind: RelationChange['kind'], other: string, state: ChangeState) =>
			shown(`k-${kind}-${other}`, { kind, other, title: 't', remove: true }, state);
		setup(ALL, [
			change('BLOCKED_BY', '4', 'sending'),
			change('BLOCKING', '5', 'deciding'),
			change('RELATED', '6', 'accepted'),
			change('PARENT', '2', 'refused'),
			change('SUBTASK', '3', 'failed'),
			change('SUBTASK', '7', 'unknown')
		]);
		const disabled = (name: string) => region().getByRole<HTMLButtonElement>('button', { name }).disabled;
		expect(disabled('Remove blocked by #4 Blocker task')).toBe(true);
		expect(disabled('Remove blocking #5 Held task')).toBe(true);
		expect(disabled('Remove related #6 Cousin task')).toBe(true);
		expect(disabled('Remove parent #2 Parent task')).toBe(false);
		expect(disabled('Remove subtask #3 Child task')).toBe(false);
		expect(disabled('Remove subtask #7 Second child')).toBe(false);
	});

	it('keeps a relation’s remove button enabled when the change in flight is of another kind', () => {
		setup(ALL, [shown('k1', { kind: 'RELATED', other: '4', title: 'Blocker task', remove: false }, 'sending')]);
		expect(region().getByRole<HTMLButtonElement>('button', { name: 'Remove blocked by #4 Blocker task' }).disabled).toBe(false);
	});

	it('offers “Relate a task” with no relation and “Relate another task” with one', () => {
		const { unmount } = setup();
		expect(region().getByRole('button', { name: 'Relate a task' })).toBeTruthy();
		expect(region().queryByRole('button', { name: 'Relate another task' })).toBeNull();
		unmount();
		setup(ALL);
		expect(region().getByRole('button', { name: 'Relate another task' })).toBeTruthy();
		expect(region().queryByRole('button', { name: 'Relate a task' })).toBeNull();
	});

	it('opens the adder in place of its button, with the five kinds after a pick', async () => {
		setup();
		await fireEvent.click(region().getByRole('button', { name: 'Relate a task' }));
		expect(region().queryByRole('button', { name: 'Relate a task' })).toBeNull();
		expect(region().getByRole('group', { name: 'Relate a task' })).toBeTruthy();
		await pick('upload');
		const kinds = within(region().getByRole('group', { name: 'How it relates' }));
		expect(kinds.getAllByRole('button').map((b) => b.textContent)).toEqual([
			'parent',
			'subtask',
			'blocked by',
			'blocking',
			'related',
			'Another task',
			'Cancel'
		]);
	});

	it('searches with the text typed', async () => {
		const { search } = setup();
		await fireEvent.click(region().getByRole('button', { name: 'Relate a task' }));
		await pick('upload');
		expect(search).toHaveBeenCalledTimes(1);
		expect(search).toHaveBeenCalledWith('upload');
	});

	it('adds the picked task as the kind chosen, then closes the adder and returns the focus', async () => {
		const { edits } = setup();
		await fireEvent.click(region().getByRole('button', { name: 'Relate a task' }));
		await pick('upload');
		await fireEvent.click(region().getByRole('button', { name: 'blocked by' }));
		await settle();
		expect(edits.onset).toHaveBeenCalledTimes(1);
		expect(edits.onset).toHaveBeenCalledWith({ kind: 'BLOCKED_BY', other: '13', title: 'Retry the upload', remove: false });
		expect(region().queryByRole('group', { name: 'Relate a task' })).toBeNull();
		expect(document.activeElement).toBe(region().getByRole('button', { name: 'Relate a task' }));
	});

	it('sends nothing and says why for a kind the relations contradict, and stays open', async () => {
		const { edits } = setup({ ...NONE, subtasks: [related('13', 'Retry the upload')] });
		await fireEvent.click(region().getByRole('button', { name: 'Relate another task' }));
		await pick('upload');
		await fireEvent.click(region().getByRole('button', { name: 'parent' }));
		expect(region().getByRole('alert').textContent).toBe(
			"#13 is this task's subtask: it cannot also be this task's parent. Remove that relation first."
		);
		await fireEvent.click(region().getByRole('button', { name: 'subtask' }));
		expect(region().getByRole('alert').textContent).toBe("#13 is already this task's subtask.");
		expect(edits.onset).not.toHaveBeenCalled();
		expect(region().getByRole('group', { name: 'Relate a task' })).toBeTruthy();
	});

	it('refuses the task itself', async () => {
		const { edits } = setup(NONE, [], vi.fn(async () => [{ ...FOUND, id: TASK }]));
		await fireEvent.click(region().getByRole('button', { name: 'Relate a task' }));
		await pick('upload');
		await fireEvent.click(region().getByRole('button', { name: 'related' }));
		expect(region().getByRole('alert').textContent).toBe('A task cannot relate to itself.');
		expect(edits.onset).not.toHaveBeenCalled();
	});

	it('shows the search’s failure as the message of its rejection', async () => {
		const { edits } = setup(NONE, [], vi.fn(async () => Promise.reject(new Error('board unreachable'))));
		await fireEvent.click(region().getByRole('button', { name: 'Relate a task' }));
		await fireEvent.input(region().getByRole('searchbox', { name: 'Task to relate' }), { target: { value: 'x' } });
		await settle();
		expect(region().getByRole('alert').textContent).toBe('Could not read the tasks: board unreachable');
		expect(edits.onset).not.toHaveBeenCalled();
	});

	it('closes the adder with its Cancel button and returns the focus, sending nothing', async () => {
		const { edits } = setup();
		await fireEvent.click(region().getByRole('button', { name: 'Relate a task' }));
		await fireEvent.click(region().getByRole('button', { name: 'Cancel' }));
		await settle();
		expect(region().queryByRole('group', { name: 'Relate a task' })).toBeNull();
		expect(document.activeElement).toBe(region().getByRole('button', { name: 'Relate a task' }));
		expect(edits.onset).not.toHaveBeenCalled();
	});

	it('closes the adder on Escape in the search', async () => {
		const { edits } = setup();
		await fireEvent.click(region().getByRole('button', { name: 'Relate a task' }));
		await fireEvent.keyDown(region().getByRole('searchbox', { name: 'Task to relate' }), { key: 'Escape' });
		await settle();
		expect(region().queryByRole('group', { name: 'Relate a task' })).toBeNull();
		expect(edits.onset).not.toHaveBeenCalled();
	});

	it('closes the adder with its Cancel button after a pick, sending nothing', async () => {
		const { edits } = setup();
		await fireEvent.click(region().getByRole('button', { name: 'Relate a task' }));
		await pick('upload');
		await fireEvent.click(within(region().getByRole('group', { name: 'How it relates' })).getByRole('button', { name: 'Cancel' }));
		await settle();
		expect(region().queryByRole('group', { name: 'Relate a task' })).toBeNull();
		expect(edits.onset).not.toHaveBeenCalled();
	});
});

describe('RelationEditor changes', () => {
	const CHANGE: RelationChange = { kind: 'BLOCKED_BY', other: '13', title: 'Retry the upload', remove: false };
	const list = () => within(screen.getByRole('list', { name: 'Relation changes' }));

	it('lists no changes when it is given none', () => {
		setup();
		expect(screen.queryByRole('list', { name: 'Relation changes' })).toBeNull();
	});

	it('labels a change and shows what state it is in', () => {
		setup(NONE, [
			shown('k1', CHANGE, 'sending'),
			shown('k2', { ...CHANGE, kind: 'RELATED', other: '14', remove: true }, 'deciding')
		]);
		const items = screen.getAllByRole('listitem');
		expect(items[0].querySelector('strong')!.textContent).toBe('Add blocked by #13');
		expect(items[0].querySelector('.title')!.textContent).toBe('Retry the upload');
		expect(items[0].querySelector('[role="status"]')!.textContent).toBe('sending…');
		expect(items[1].querySelector('strong')!.textContent).toBe('Remove related #14');
		expect(items[1].querySelector('[role="status"]')!.textContent).toBe('sent · waiting for Gordon to decide');
	});

	it('shows a failed send’s error and hands retry and dismiss the item’s key', async () => {
		const { edits } = setup(NONE, [shown('k7', CHANGE, 'failed', { error: 'no such other task' })]);
		expect(list().getByRole('alert').textContent).toBe('not sent: no such other task');
		await fireEvent.click(list().getByRole('button', { name: 'Retry' }));
		expect(edits.onretry).toHaveBeenCalledTimes(1);
		expect(edits.onretry).toHaveBeenCalledWith('k7');
		await fireEvent.click(list().getByRole('button', { name: 'Dismiss' }));
		expect(edits.ondismiss).toHaveBeenCalledTimes(1);
		expect(edits.ondismiss).toHaveBeenCalledWith('k7');
	});

	it('undoes an accepted add with the opposite change, and an accepted removal with an add', async () => {
		const { edits } = setup(NONE, [
			shown('k1', CHANGE, 'accepted'),
			shown('k2', { ...CHANGE, kind: 'PARENT', other: '2', title: 'Parent task', remove: true }, 'accepted')
		]);
		const items = screen.getAllByRole('listitem');
		expect(items[0].querySelector('[role="status"]')!.textContent).toBe('accepted · shows once Gordon applies it');
		expect(items[1].querySelector('[role="status"]')!.textContent).toBe('accepted · goes once Gordon applies it');
		await fireEvent.click(within(items[0]).getByRole('button', { name: 'Undo' }));
		expect(edits.onset).toHaveBeenLastCalledWith({ kind: 'BLOCKED_BY', other: '13', title: 'Retry the upload', remove: true });
		await fireEvent.click(within(items[1]).getByRole('button', { name: 'Undo' }));
		expect(edits.onset).toHaveBeenLastCalledWith({ kind: 'PARENT', other: '2', title: 'Parent task', remove: false });
		expect(edits.onset).toHaveBeenCalledTimes(2);
	});

	it('says the worker’s refusal and dismisses it by key', async () => {
		const { edits } = setup(NONE, [
			shown('k3', CHANGE, 'refused', { outcome: { state: 'refused', unchanged: false, reason: 'relation-cycle' } })
		]);
		expect(list().getByRole('alert').textContent).toBe('refused: it would close a cycle: the other task already depends on this one');
		await fireEvent.click(list().getByRole('button', { name: 'Dismiss' }));
		expect(edits.ondismiss).toHaveBeenCalledWith('k3');
	});
});
