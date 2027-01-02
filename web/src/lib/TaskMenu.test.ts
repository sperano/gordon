import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { ROW_COMMANDS, rowCommands, type RowCommand, type RowCommandSpec } from './commands';
import TaskMenu from './TaskMenu.svelte';

function spec(command: RowCommand): RowCommandSpec {
	return ROW_COMMANDS.find((c) => c.command === command) as RowCommandSpec;
}

const CLOSES = [spec('completeTask'), spec('closeTask'), spec('deleteTask')];

function setup(over: { projects?: string[]; commands?: RowCommandSpec[]; relate?: boolean; busy?: string[] } = {}) {
	const onmove = vi.fn();
	const onsend = vi.fn();
	const onrelate = vi.fn();
	render(TaskMenu, {
		projects: over.projects ?? ['dummy', 'sillage'],
		commands: over.commands ?? CLOSES,
		onrelate: over.relate === false ? undefined : onrelate,
		busy: new Set(over.busy ?? []),
		onmove,
		onsend
	});
	return { onmove, onsend, onrelate };
}

async function open() {
	await fireEvent.click(screen.getByRole('button', { name: 'Task ▾' }));
	return screen.getByRole('menu', { name: 'Task' });
}

function labels(menu: HTMLElement) {
	return within(menu)
		.getAllByRole('menuitem')
		.map((i) => i.textContent);
}

describe('TaskMenu', () => {
	it('lists Move, Relate, the closes and Delete, Delete in red', async () => {
		setup();
		const menu = await open();
		expect(labels(menu)).toEqual(['Move to project…', 'Relate a task…', 'Close as done', "Close as won't do", 'Delete']);
		expect(within(menu).getByRole('menuitem', { name: 'Delete' }).classList.contains('danger')).toBe(true);
		expect(within(menu).getByRole('menuitem', { name: "Close as won't do" }).classList.contains('danger')).toBe(false);
	});

	it('leaves out Move without a project to move to, and Relate without a picker', async () => {
		setup({ projects: [], relate: false, commands: [spec('deleteTask')] });
		expect(labels(await open())).toEqual(['Delete']);
	});

	it('shows no menu at all when nothing applies', () => {
		setup({ projects: [], relate: false, commands: [] });
		expect(screen.queryByRole('button', { name: 'Task ▾' })).toBeNull();
	});

	it('lists the projects under Move, moves to the one picked, and goes back', async () => {
		const { onmove } = setup();
		let menu = await open();
		await fireEvent.click(within(menu).getByRole('menuitem', { name: 'Move to project…' }));
		menu = screen.getByRole('menu', { name: 'Task' });
		expect(labels(menu)).toEqual(['◂ Back', 'dummy', 'sillage']);
		await fireEvent.click(within(menu).getByRole('menuitem', { name: '◂ Back' }));
		menu = screen.getByRole('menu', { name: 'Task' });
		expect(labels(menu)[0]).toBe('Move to project…');
		await fireEvent.click(within(menu).getByRole('menuitem', { name: 'Move to project…' }));
		await fireEvent.click(screen.getByRole('menuitem', { name: 'sillage' }));
		expect(onmove).toHaveBeenCalledWith('sillage');
		expect(screen.queryByRole('menu')).toBeNull();
		// Opened again, it starts from its own items.
		expect(labels(await open())[0]).toBe('Move to project…');
	});

	it('waits on a move or a command on its way', async () => {
		const { onmove, onsend } = setup({ busy: ['moveTask', 'deleteTask'] });
		const menu = await open();
		const move = within(menu).getByRole('menuitem', { name: 'Move to project…' });
		expect(move.getAttribute('title')).toBe('A move is on its way.');
		await fireEvent.click(move);
		await fireEvent.click(within(menu).getByRole('menuitem', { name: 'Delete' }));
		expect(onmove).not.toHaveBeenCalled();
		expect(onsend).not.toHaveBeenCalled();
		expect(within(menu).getByRole('menuitem', { name: 'Delete' }).getAttribute('title')).toBe('On its way.');
	});

	it('opens the relation picker', async () => {
		const { onrelate } = setup();
		await fireEvent.click(within(await open()).getByRole('menuitem', { name: 'Relate a task…' }));
		expect(onrelate).toHaveBeenCalledTimes(1);
	});

	it('asks before a delete, and sends it once confirmed', async () => {
		const { onsend } = setup();
		await fireEvent.click(within(await open()).getByRole('menuitem', { name: 'Delete' }));
		expect(onsend).not.toHaveBeenCalled();
		const confirm = screen.getByRole('group', { name: 'Confirm' });
		expect(within(confirm).getByRole('alert').textContent).toBe(spec('deleteTask').confirm);
		await fireEvent.click(within(confirm).getByRole('button', { name: 'Delete' }));
		expect(onsend).toHaveBeenCalledWith(spec('deleteTask'));
		expect(screen.queryByRole('group', { name: 'Confirm' })).toBeNull();
	});

	it('keeps the task as is when the question is declined', async () => {
		const { onsend } = setup();
		await fireEvent.click(within(await open()).getByRole('menuitem', { name: "Close as won't do" }));
		expect(screen.getByRole('alert').textContent).toBe(spec('closeTask').confirm);
		await fireEvent.click(screen.getByRole('button', { name: 'Keep as is' }));
		expect(onsend).not.toHaveBeenCalled();
		expect(screen.queryByRole('group', { name: 'Confirm' })).toBeNull();
	});

	it('closes at once when the close asks nothing (no live run)', async () => {
		const closes = rowCommands('BACKLOG', [], []).filter((c) => c.command === 'completeTask');
		const { onsend } = setup({ commands: closes });
		await fireEvent.click(within(await open()).getByRole('menuitem', { name: 'Close as done' }));
		expect(onsend).toHaveBeenCalledWith(closes[0]);
		expect(screen.queryByRole('group', { name: 'Confirm' })).toBeNull();
	});
});
