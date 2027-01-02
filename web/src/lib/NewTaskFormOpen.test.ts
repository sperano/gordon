// The full form with onopen: the draft stays while the task is created,
// then the created task's page opens.
import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Outcome } from './commands';
import NewTaskForm from './NewTaskForm.svelte';
import { DISPATCH } from './inbox';
import { emptyDraft, PLAN_NOW } from './newtask';
import { fakeApi, keys, OPTIONS } from './newtask.fixture';
import { CREATE_POLL_LIMIT_MS, CREATE_POLL_MS } from './newtaskoutcome';

beforeEach(() => {
	vi.useFakeTimers();
});

afterEach(() => {
	vi.useRealTimers();
});

async function settle(ms = 0) {
	await act(() => vi.advanceTimersByTimeAsync(ms));
}

/** The form with onopen, answering outcomes in turn (the last one again once they run out). */
function mount(...outcomes: Outcome[]) {
	const { api } = fakeApi();
	let asked = 0;
	const outcome = vi.fn(async (): Promise<Outcome> => outcomes[Math.min(asked++, outcomes.length - 1)]);
	const opened: string[] = [];
	const made: string[] = [];
	render(NewTaskForm, {
		options: OPTIONS,
		initial: emptyDraft(OPTIONS, 'gordon'),
		create: api.create,
		upload: api.upload,
		loadTasks: api.tasks,
		loadTask: api.task,
		newKey: keys(),
		outcome,
		oncreated: (p: string) => made.push(p),
		onopen: (id: string) => opened.push(id)
	});
	return { api, opened, made };
}

function idea(): HTMLTextAreaElement {
	return screen.getByLabelText<HTMLTextAreaElement>('Idea');
}

function button(name: string): HTMLButtonElement {
	return screen.getByRole<HTMLButtonElement>('button', { name });
}

/** Every kind of draft control: the idea, the project, attachments, a relation, an execution
 * setting and a flag. */
function fields(): HTMLElement[] {
	return ['Idea', 'Project', 'Attach files', 'Parent', 'Agent', 'Local'].map((l) => screen.getByLabelText(l));
}

const ALL_LOCKED = [true, true, true, true, true, true];
const NONE_LOCKED = ALL_LOCKED.map(() => false);

async function save(text: string) {
	await fireEvent.input(idea(), { target: { value: text } });
	await fireEvent.click(button('Save for later'));
	await settle();
}

describe('NewTaskForm opening the created task', () => {
	it('keeps the draft while the task is created, then opens its page', async () => {
		const { api, opened, made } = mount({ state: 'waiting' }, { state: 'recorded', task: '42' });
		await save('Fix it');
		expect(made).toEqual(['gordon']);
		expect(idea().value).toBe('Fix it');
		expect(screen.getByRole('status').textContent).toContain('Creating “Fix it” in gordon…');
		await settle(CREATE_POLL_MS);
		expect(opened).toEqual([]);
		await settle(CREATE_POLL_MS);
		expect(opened).toEqual(['42']);
		expect(api.create).toHaveBeenCalledTimes(1);
	});

	it('takes no second save, by button or Ctrl+Enter, while the task is created', async () => {
		const { api } = mount({ state: 'waiting' });
		await save('Fix it');
		expect(['Save for later', 'Plan', DISPATCH].map((n) => button(n).disabled)).toEqual([true, true, true]);
		await fireEvent.keyDown(idea(), { key: 'Enter', ctrlKey: true });
		await settle();
		expect(api.create).toHaveBeenCalledTimes(1);
	});

	it('takes no edit or attachment while the task is created, and takes them again once it was not', async () => {
		const { api } = mount({ state: 'waiting' }, { state: 'failed', reason: 'no agent user' });
		await save('Fix it');
		expect(fields().map((f) => f.matches(':disabled'))).toEqual(ALL_LOCKED);
		const dropped = await fireEvent.drop(screen.getByRole('form', { name: 'New task' }), {
			dataTransfer: { files: [new File(['x'], 'drop.png', { type: 'image/png' })], types: ['Files'] }
		});
		expect(dropped).toBe(false);
		await settle();
		expect(api.upload).not.toHaveBeenCalled();
		await settle(CREATE_POLL_MS * 2);
		expect(screen.getByRole('alert').textContent).toContain('was not created');
		expect(fields().map((f) => f.matches(':disabled'))).toEqual(NONE_LOCKED);
	});

	it('takes no edit or attachment while the task is stored, so the no-answer clear starts a new draft', async () => {
		const { api } = mount({ state: 'waiting' });
		let release: () => void = () => {};
		api.create.mockImplementationOnce(
			(draft) =>
				new Promise((resolve) => {
					release = () => resolve({ project: draft.project, command: 'create-task', duplicate: false });
				})
		);
		await save('Fix it');
		expect(fields().map((f) => f.matches(':disabled'))).toEqual(ALL_LOCKED);
		const dropped = await fireEvent.drop(screen.getByRole('form', { name: 'New task' }), {
			dataTransfer: { files: [new File(['x'], 'drop.png', { type: 'image/png' })], types: ['Files'] }
		});
		expect(dropped).toBe(false);
		await settle();
		expect(api.upload).not.toHaveBeenCalled();
		release();
		await settle();
		expect(fields().map((f) => f.matches(':disabled'))).toEqual(ALL_LOCKED);
		await settle(CREATE_POLL_LIMIT_MS + CREATE_POLL_MS);
		expect(idea().value).toBe('');
		expect(fields().map((f) => f.matches(':disabled'))).toEqual(NONE_LOCKED);
	});

	it('keeps the draft after a refusal, with nothing to give back, and saves it next under a new key', async () => {
		const { api, opened } = mount({ state: 'refused', unchanged: false, reason: 'unknown-agent' }, { state: 'waiting' });
		await save('Fix it');
		await settle(CREATE_POLL_MS);
		expect(opened).toEqual([]);
		expect(idea().value).toBe('Fix it');
		const alert = screen.getByRole('alert');
		expect(alert.textContent?.trim()).toBe('“Fix it” was not created in gordon: refused: unknown-agent.');
		expect(within(alert).queryByRole('button')).toBeNull();
		await fireEvent.keyDown(idea(), { key: 'Enter', ctrlKey: true });
		await settle();
		expect(api.create.mock.calls.map((c) => [c[1], c[2]])).toEqual([
			['k1', false],
			['k2', PLAN_NOW]
		]);
	});

	it('gives back the draft that was sent once it was edited after a failure', async () => {
		mount({ state: 'failed', reason: 'no agent user' });
		await save('Fix it');
		await settle(CREATE_POLL_MS);
		await fireEvent.input(idea(), { target: { value: 'Fix it later' } });
		await fireEvent.click(within(screen.getByRole('alert')).getByRole('button', { name: 'Edit it again' }));
		expect(idea().value).toBe('Fix it');
	});

	it('starts a new draft when Gordon created the task without naming it', async () => {
		const { opened } = mount({ state: 'recorded' });
		await save('Fix it');
		await settle(CREATE_POLL_MS);
		expect(opened).toEqual([]);
		expect(idea().value).toBe('');
		expect(screen.getByRole('status').textContent).toContain('“Fix it” was created in gordon: it waits in the backlog.');
	});

	it('starts a new draft when Gordon did not say in time, and takes saves again', async () => {
		const { opened } = mount({ state: 'waiting' });
		await save('Fix it');
		await settle(CREATE_POLL_LIMIT_MS + CREATE_POLL_MS);
		expect(opened).toEqual([]);
		expect(idea().value).toBe('');
		expect(button('Save for later').disabled).toBe(true);
		await fireEvent.input(idea(), { target: { value: 'Fix that' } });
		expect(button('Save for later').disabled).toBe(false);
	});
});
