import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import NewTaskDialog from './NewTaskDialog.svelte';
import { PROJECT_STORAGE_KEY } from './newtask';
import { fakeApi, keys, parsed } from './newtask.fixture';

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

function storage(initial: Record<string, string> = {}) {
	const held = new Map(Object.entries(initial));
	return { held, getItem: (k: string) => held.get(k) ?? null, setItem: (k: string, v: string) => void held.set(k, v) };
}

async function open(project: string | null = null, store = storage()) {
	const { api, created } = fakeApi((line, p) => parsed(line, { project: p }));
	const onclose = vi.fn();
	const oncreated = vi.fn();
	render(NewTaskDialog, { api, project, newKey: keys(), storage: store, onclose, oncreated });
	await settle();
	return { api, created, onclose, oncreated, store };
}

function line() {
	return screen.getByRole<HTMLInputElement>('textbox', { name: 'Quick add' });
}

describe('NewTaskDialog', () => {
	it('is a modal dialog on the quick-add line, focused', async () => {
		await open();
		const dialog = screen.getByRole('dialog', { name: 'New task' });
		expect(dialog.getAttribute('aria-modal')).toBe('true');
		expect(document.activeElement).toBe(line());
	});

	it('closes on Escape, on its button and on the backdrop', async () => {
		const { onclose } = await open();
		await fireEvent.keyDown(line(), { key: 'Escape' });
		await fireEvent.click(screen.getByRole('button', { name: 'Close' }));
		await fireEvent.click(document.querySelector('.backdrop')!);
		expect(onclose).toHaveBeenCalledTimes(3);
	});

	it('gives the focus back to what opened it', async () => {
		const opener = document.createElement('button');
		document.body.append(opener);
		opener.focus();
		const { api } = fakeApi();
		const { unmount } = render(NewTaskDialog, { api, onclose: () => {} });
		await settle();
		expect(document.activeElement).not.toBe(opener);
		unmount();
		expect(document.activeElement).toBe(opener);
		opener.remove();
	});

	it('keeps Tab inside: from the last control back to the first', async () => {
		await open();
		await fireEvent.input(line(), { target: { value: 'Fix it' } });
		await fireEvent.keyDown(line(), { key: 'Tab' });
		await settle();
		const buttons = screen.getAllByRole('button');
		const last = buttons[buttons.length - 1];
		expect(last.textContent).toBe('Chat now');
		last.focus();
		const tab = new KeyboardEvent('keydown', { key: 'Tab', bubbles: true, cancelable: true });
		last.dispatchEvent(tab);
		expect(tab.defaultPrevented).toBe(true);
		expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Close' }));
	});

	it('parses a line in the page\'s project, else the last one used', async () => {
		const board = await open('wiki', storage({ [PROJECT_STORAGE_KEY]: 'gordon' }));
		await fireEvent.input(line(), { target: { value: 'T' } });
		await fireEvent.keyDown(line(), { key: 'Enter' });
		await settle();
		expect(board.api.parse.mock.calls).toEqual([['T', 'wiki']]);
		expect(board.created[0].draft.project).toBe('wiki');
		expect(board.store.held.get(PROJECT_STORAGE_KEY)).toBe('wiki');
	});

	it("tells of a task the line stored, with its project", async () => {
		const { oncreated } = await open('wiki');
		await fireEvent.input(line(), { target: { value: 'T' } });
		await fireEvent.keyDown(line(), { key: 'Enter' });
		await settle();
		expect(oncreated.mock.calls).toEqual([['wiki']]);
	});

	it('tells of a task the full form stored, with its project', async () => {
		const { oncreated } = await open('gordon');
		await fireEvent.input(line(), { target: { value: 'Fix it' } });
		await fireEvent.keyDown(line(), { key: 'Tab' });
		await settle();
		expect(oncreated).not.toHaveBeenCalled();
		await fireEvent.click(screen.getByRole('button', { name: 'Save for later' }));
		await settle();
		expect(oncreated.mock.calls).toEqual([['gordon']]);
	});

	it('falls back on the last project used, when it is still configured', async () => {
		const last = await open(null, storage({ [PROJECT_STORAGE_KEY]: 'wiki' }));
		await fireEvent.input(line(), { target: { value: 'T' } });
		await fireEvent.keyDown(line(), { key: 'Enter' });
		await settle();
		expect(last.api.parse.mock.calls).toEqual([['T', 'wiki']]);
	});

	it('names no project for one that is gone', async () => {
		const gone = await open('retired', storage({ [PROJECT_STORAGE_KEY]: 'retired' }));
		await fireEvent.input(line(), { target: { value: 'T' } });
		await fireEvent.keyDown(line(), { key: 'Tab' });
		await settle();
		expect(gone.api.parse.mock.calls).toEqual([['T', null]]);
	});

	it('swaps the line for the full form on Tab, prefilled', async () => {
		await open('gordon');
		await fireEvent.input(line(), { target: { value: 'Fix it' } });
		await fireEvent.keyDown(line(), { key: 'Tab' });
		await settle();
		expect(screen.queryByRole('textbox', { name: 'Quick add' })).toBeNull();
		const idea = screen.getByLabelText<HTMLTextAreaElement>('Idea');
		expect(idea.value).toBe('Fix it');
		expect(document.activeElement).toBe(idea);
		expect(screen.getByRole('dialog', { name: 'New task' }).className).toContain('form');
	});

	it('says so when the projects cannot be read, and reads them again', async () => {
		const { api } = fakeApi();
		api.options.mockRejectedValueOnce(new Error('database unavailable'));
		render(NewTaskDialog, { api, onclose: () => {} });
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('Could not read the projects: database unavailable');
		await fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
		await settle();
		expect(line()).toBeTruthy();
	});

	it('says so when no project is configured', async () => {
		const { api } = fakeApi();
		api.options.mockResolvedValueOnce([]);
		render(NewTaskDialog, { api, onclose: () => {} });
		await settle();
		expect(screen.getByText(/No project is configured/)).toBeTruthy();
	});
});
