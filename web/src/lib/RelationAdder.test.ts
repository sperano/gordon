import { SEARCH_DEBOUNCE_MS } from './newtask';
import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { TASKS } from './newtask.fixture';
import RelationAdder from './RelationAdder.svelte';
import { EDIT_KINDS } from './relations';

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, SEARCH_DEBOUNCE_MS)));
}

function setup(problem: (kind: string) => string | undefined = () => undefined, initial = '') {
	const onadd = vi.fn();
	const oncancel = vi.fn();
	const search = vi.fn(async (q: string) => TASKS.filter((t) => t.title.toLowerCase().includes(q.toLowerCase())));
	render(RelationAdder, { kinds: EDIT_KINDS, search, initial, problem, onadd, oncancel });
	const box = () => screen.getByRole<HTMLInputElement>('searchbox', { name: 'Task to relate' });
	return { onadd, oncancel, search, box };
}

async function find(box: HTMLInputElement, text: string) {
	await fireEvent.input(box, { target: { value: text } });
	await settle();
}

describe('RelationAdder', () => {
	it('opens on its search, focused, and sends nothing for a task alone', async () => {
		const { onadd, box } = setup();
		expect(document.activeElement).toBe(box());
		await find(box(), 'retry');
		await fireEvent.click(screen.getByRole('button', { name: /Retry the upload/ }));
		expect(onadd).not.toHaveBeenCalled();
		expect(screen.getByRole('group', { name: 'How it relates' })).toBeTruthy();
		expect(document.activeElement).toBe(screen.getByRole('button', { name: 'parent' }));
	});

	it('sends the task with the kind chosen', async () => {
		const { onadd, box } = setup();
		await find(box(), 'retry');
		await fireEvent.keyDown(box(), { key: 'Enter' });
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'blocked by' }));
		expect(onadd.mock.calls).toEqual([['BLOCKED_BY', TASKS[0]]]);
	});

	it('offers each kind', async () => {
		const { box } = setup();
		await find(box(), 'page');
		await fireEvent.keyDown(box(), { key: 'Enter' });
		await settle();
		for (const name of ['parent', 'subtask', 'blocked by', 'blocking', 'related']) {
			expect(screen.getByRole('button', { name })).toBeTruthy();
		}
	});

	it('says why a kind is wrong instead of sending it, and lets another be chosen', async () => {
		const { onadd, box } = setup((kind) => (kind === 'PARENT' ? '#12 is already this task’s parent.' : undefined));
		await find(box(), 'add');
		await fireEvent.keyDown(box(), { key: 'Enter' });
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'parent' }));
		expect(screen.getByRole('alert').textContent).toBe('#12 is already this task’s parent.');
		expect(onadd).not.toHaveBeenCalled();
		await fireEvent.click(screen.getByRole('button', { name: 'related' }));
		expect(onadd.mock.calls).toEqual([['RELATED', TASKS[0]]]);
	});

	it('goes back to the search for another task', async () => {
		const { box } = setup();
		await find(box(), 'add');
		await fireEvent.keyDown(box(), { key: 'Enter' });
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Another task' }));
		await settle();
		expect(document.activeElement).toBe(box());
	});

	it('cancels on Escape with what was typed, and on Cancel', async () => {
		const { oncancel, box } = setup();
		await find(box(), 'ret');
		await fireEvent.keyDown(box(), { key: 'Escape' });
		expect(oncancel.mock.calls).toEqual([['ret']]);
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
		expect(oncancel).toHaveBeenCalledTimes(2);
	});

	it('searches what it starts with, and says when the tasks cannot be read', async () => {
		const { search } = setup(undefined, 'retry');
		await settle();
		expect(search).toHaveBeenCalledWith('retry');
		expect(screen.getAllByRole('button', { name: /retry/i }).length).toBe(2);
	});
});
