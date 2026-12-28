import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import BranchDialog from './BranchDialog.svelte';
import { fakeApi, keys } from './newtask.fixture';
import type { Draft } from './newtask';
import { entry, thread } from './thread.fixture';
import type { Entry, TaskSummary } from './thread';

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

const BRANCHED = entry(5, { author: 'eric', body: '<p>Retry the upload</p><p>after a pause</p>' });

function mount(over: { task?: Partial<TaskSummary>; entry?: Entry; api?: ReturnType<typeof fakeApi>['api'] } = {}) {
	const fake = fakeApi();
	const api = over.api ?? fake.api;
	const onbranched = vi.fn();
	const onclose = vi.fn();
	const task = { ...thread().task, ...over.task };
	const view = render(BranchDialog, { api, task, entry: over.entry ?? BRANCHED, newKey: keys(), onbranched, onclose });
	return { ...view, api, created: fake.created, onbranched, onclose };
}

describe('BranchDialog', () => {
	it('is headed for a subtask on an ordinary task', async () => {
		mount();
		await settle();
		const dialog = screen.getByRole('dialog', { name: 'Branch into a subtask' });
		expect(dialog.getAttribute('aria-modal')).toBe('true');
		expect(screen.getByRole('heading', { level: 2 }).textContent).toBe('Branch into a subtask');
	});

	it.each(['GLOBAL_CHAT', 'PROJECT_CHAT'] as const)('is headed for a new task on a %s task', async (kind) => {
		mount({ task: { kind } });
		await settle();
		expect(screen.getByRole('dialog', { name: 'Branch into a new task' })).toBeTruthy();
		expect(screen.queryByRole('dialog', { name: 'Branch into a subtask' })).toBeNull();
	});

	it('says it reads the projects while the options load, with no form yet', async () => {
		const { api } = fakeApi();
		api.options.mockReturnValueOnce(new Promise(() => {}));
		mount({ api });
		await settle();
		expect(screen.getByText('Reading the projects…')).toBeTruthy();
		expect(screen.queryByRole('alert')).toBeNull();
		expect(screen.queryByLabelText('Idea')).toBeNull();
	});

	it('shows the failure when the projects cannot be read, and no form', async () => {
		const { api } = fakeApi();
		api.options.mockRejectedValueOnce(new Error('database unavailable'));
		mount({ api });
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('Could not read the projects: database unavailable');
		expect(screen.queryByText('Reading the projects…')).toBeNull();
		expect(screen.queryByLabelText('Idea')).toBeNull();
	});

	it('shows a thrown non-Error as text in the failure', async () => {
		const { api } = fakeApi();
		api.options.mockRejectedValueOnce('refused');
		mount({ api });
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('Could not read the projects: refused');
	});

	it('says no task can be created when no project is configured', async () => {
		const { api } = fakeApi();
		api.options.mockResolvedValueOnce([]);
		mount({ api });
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('No project is configured: no task can be created.');
		expect(screen.queryByLabelText('Idea')).toBeNull();
	});

	it('reads the options once', async () => {
		const { api } = mount();
		await settle();
		expect(api.options).toHaveBeenCalledTimes(1);
	});

	it('opens the form prefilled from the message and the task, its title folded into the one idea field', async () => {
		mount({ task: { id: '1', project: 'wiki', title: 'Add retry' } });
		await settle();
		const dialog = screen.getByRole('dialog');
		expect(dialog.contains(screen.getByLabelText('Idea'))).toBe(true);
		expect(screen.getByLabelText<HTMLSelectElement>('Project').value).toBe('wiki');
		expect(screen.getByLabelText<HTMLTextAreaElement>('Idea').value).toBe(
			'Retry the upload\n\n> Retry the upload\n> after a pause\n\nBranched from a message by eric in “Add retry”.\n'
		);
	});

	it('prefills a plain task of the first project from the global chat', async () => {
		mount({ task: { kind: 'GLOBAL_CHAT', project: 'wiki' } });
		await settle();
		expect(screen.getByLabelText<HTMLSelectElement>('Project').value).toBe('gordon');
		expect(screen.getByLabelText<HTMLTextAreaElement>('Idea').value).toBe(
			'Retry the upload\n\n> Retry the upload\n> after a pause\n\nBranched from a message by eric in the global chat.\n'
		);
	});

	it('stores the branch with the exact draft and key, then tells and closes', async () => {
		const { api, created, onbranched, onclose } = mount({ task: { id: '1', project: 'gordon', title: 'Add retry' } });
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Save for later' }));
		await settle();
		expect(api.create).toHaveBeenCalledTimes(1);
		expect(created).toHaveLength(1);
		const draft: Draft = created[0].draft;
		expect(created[0].key).toBe('k1');
		expect(created[0].send).toBe(false);
		expect(draft.project).toBe('gordon');
		// The title folds into the idea field: the draft sent carries none of its own.
		expect(draft.title).toBe('');
		expect(draft.description).toBe(
			'Retry the upload\n\n> Retry the upload\n> after a pause\n\nBranched from a message by eric in “Add retry”.\n'
		);
		expect(draft.relations).toEqual([{ kind: 'PARENT', task: '1', title: 'Add retry' }]);
		expect(draft.branchedFrom).toEqual({ entry: '5', parent: '1' });
		expect(onbranched.mock.calls).toEqual([[{ project: 'gordon', key: 'k1', title: 'Retry the upload', branch: true }]]);
		expect(onclose).toHaveBeenCalledTimes(1);
	});

	it('sends the edited idea and reports no branch once the parent is removed', async () => {
		const { created, onbranched } = mount({ task: { id: '1', project: 'gordon', title: 'Add retry' } });
		await settle();
		const idea = screen.getByLabelText<HTMLTextAreaElement>('Idea');
		await fireEvent.input(idea, { target: { value: idea.value.replace('Retry the upload\n\n', ' Retried \n') } });
		await fireEvent.click(screen.getByRole('button', { name: 'Remove parent #1' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Save for later' }));
		await settle();
		expect(created[0].draft.title).toBe('');
		expect(created[0].draft.description.startsWith(' Retried \n')).toBe(true);
		expect(created[0].draft.relations).toEqual([]);
		expect(onbranched.mock.calls).toEqual([[{ project: 'gordon', key: 'k1', title: 'Retried', branch: false }]]);
	});

	it('does not tell or close when the create fails', async () => {
		const { api, onbranched, onclose } = mount();
		api.create.mockRejectedValueOnce(new Error('boom'));
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Save for later' }));
		await settle();
		expect(screen.getByText('Could not save the task: boom')).toBeTruthy();
		expect(onbranched).not.toHaveBeenCalled();
		expect(onclose).not.toHaveBeenCalled();
	});

	it('closes on Escape, with the default prevented', async () => {
		const { onclose } = mount();
		await settle();
		const esc = new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true });
		screen.getByLabelText('Idea').dispatchEvent(esc);
		expect(esc.defaultPrevented).toBe(true);
		expect(onclose).toHaveBeenCalledTimes(1);
	});

	it('closes on Escape while the projects are still loading', async () => {
		const { api } = fakeApi();
		api.options.mockReturnValueOnce(new Promise(() => {}));
		const { onclose } = mount({ api });
		await fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' });
		expect(onclose).toHaveBeenCalledTimes(1);
	});

	it('closes on its Close button and on the backdrop, one call each', async () => {
		const { onclose } = mount();
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Close' }));
		expect(onclose).toHaveBeenCalledTimes(1);
		await fireEvent.click(document.querySelector('.backdrop')!);
		expect(onclose).toHaveBeenCalledTimes(2);
	});

	it('does not close on another key', async () => {
		const { onclose } = mount();
		await settle();
		await fireEvent.keyDown(screen.getByRole('dialog'), { key: 'a' });
		expect(onclose).not.toHaveBeenCalled();
	});

	it('keeps Tab inside: from the last control to the Close button, and back with Shift', async () => {
		mount();
		await settle();
		const buttons = screen.getAllByRole('button');
		const last = buttons[buttons.length - 1];
		const close = screen.getByRole('button', { name: 'Close' });
		last.focus();
		const tab = new KeyboardEvent('keydown', { key: 'Tab', bubbles: true, cancelable: true });
		last.dispatchEvent(tab);
		expect(tab.defaultPrevented).toBe(true);
		expect(document.activeElement).toBe(close);
		const back = new KeyboardEvent('keydown', { key: 'Tab', shiftKey: true, bubbles: true, cancelable: true });
		close.dispatchEvent(back);
		expect(back.defaultPrevented).toBe(true);
		expect(document.activeElement).toBe(last);
	});

	it('focuses the dialog on mount', () => {
		mount();
		expect(document.activeElement).toBe(screen.getByRole('dialog'));
	});

	it('gives the focus back to the opener on unmount', async () => {
		const opener = document.createElement('button');
		document.body.append(opener);
		opener.focus();
		const { unmount } = mount();
		await settle();
		expect(document.activeElement).not.toBe(opener);
		unmount();
		expect(document.activeElement).toBe(opener);
		opener.remove();
	});
});
