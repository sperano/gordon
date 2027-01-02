// The quick-add line with onopen: the line stays while the task is
// created, then the created task's page opens.
import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Outcome } from './commands';
import type { Draft } from './newtask';
import { fakeApi, keys, OPTIONS, parsed } from './newtask.fixture';
import { CREATE_POLL_LIMIT_MS, CREATE_POLL_MS } from './newtaskoutcome';
import QuickAdd from './QuickAdd.svelte';

const DELAY = 100;
const CREATING = 'Creating “Fix it” in gordon…';

beforeEach(() => {
	vi.useFakeTimers();
});

afterEach(() => {
	vi.useRealTimers();
});

async function settle(ms = 0) {
	await act(() => vi.advanceTimersByTimeAsync(ms));
}

/** The line with onopen, answering outcomes in turn (the last one again once they run out). */
function mount(...outcomes: Outcome[]) {
	const { api } = fakeApi((line, project) => parsed(line, { project }));
	let asked = 0;
	const outcome = vi.fn(async (): Promise<Outcome> => outcomes[Math.min(asked++, outcomes.length - 1)]);
	const opened: string[] = [];
	const forms: Draft[] = [];
	render(QuickAdd, {
		options: OPTIONS,
		project: 'gordon',
		parse: api.parse,
		create: api.create,
		newKey: keys(),
		onform: (draft: Draft) => forms.push(draft),
		onopen: (id: string) => opened.push(id),
		outcome,
		parseDelayMs: DELAY
	});
	return { api, outcome, opened, forms, line: screen.getByRole<HTMLInputElement>('textbox', { name: 'Quick add' }) };
}

async function save(line: HTMLInputElement, text: string) {
	await fireEvent.input(line, { target: { value: text } });
	await fireEvent.keyDown(line, { key: 'Enter' });
	await settle();
}

describe('QuickAdd opening the created task', () => {
	it('keeps the line, read-only, while the task is created, then opens its page', async () => {
		const { api, opened, line } = mount({ state: 'waiting' }, { state: 'recorded', task: '42' });
		await save(line, 'Fix it');
		expect(line.value).toBe('Fix it');
		expect(line.readOnly).toBe(true);
		expect(screen.getByRole('status').textContent).toBe(CREATING);
		await settle(CREATE_POLL_MS);
		expect(opened).toEqual([]);
		await settle(CREATE_POLL_MS);
		expect(opened).toEqual(['42']);
		expect(api.create).toHaveBeenCalledTimes(1);
	});

	it('takes no second save and opens no form while the task is created', async () => {
		const { api, forms, line } = mount({ state: 'waiting' });
		await save(line, 'Fix it');
		await fireEvent.keyDown(line, { key: 'Enter', shiftKey: true });
		await fireEvent.keyDown(line, { key: 'Tab' });
		await settle(DELAY);
		expect(api.create).toHaveBeenCalledTimes(1);
		expect(forms).toEqual([]);
	});

	it('keeps the line read-only and opens no form while the task is stored', async () => {
		const { api, forms, line } = mount({ state: 'waiting' });
		let release: () => void = () => {};
		api.create.mockImplementationOnce(
			(draft) =>
				new Promise((resolve) => {
					release = () => resolve({ project: draft.project, command: 'create-task', duplicate: false });
				})
		);
		await save(line, 'Fix it');
		expect(line.readOnly).toBe(true);
		await fireEvent.keyDown(line, { key: 'Tab' });
		await settle(DELAY);
		expect(forms).toEqual([]);
		release();
		await settle();
		expect(line.readOnly).toBe(true);
		await settle(CREATE_POLL_LIMIT_MS + CREATE_POLL_MS);
		expect(line.value).toBe('');
		expect(line.readOnly).toBe(false);
	});

	it('keeps the line after a failure, with nothing to give back, and saves it next under a new key', async () => {
		const { api, opened, line } = mount({ state: 'failed', reason: 'no agent user' }, { state: 'waiting' });
		await save(line, 'Fix it');
		await settle(CREATE_POLL_MS);
		expect(opened).toEqual([]);
		expect(line.value).toBe('Fix it');
		expect(line.readOnly).toBe(false);
		const alert = screen.getByRole('alert');
		expect(alert.textContent?.trim()).toBe('“Fix it” was not created in gordon: failed: no agent user.');
		expect(within(alert).queryByRole('button')).toBeNull();
		await fireEvent.keyDown(line, { key: 'Enter' });
		await settle();
		expect(api.create.mock.calls.map((c) => c[1])).toEqual(['k1', 'k2']);
	});

	it('clears the line when Gordon created the task without naming it', async () => {
		const { opened, line } = mount({ state: 'recorded' });
		await save(line, 'Fix it');
		await settle(CREATE_POLL_MS);
		expect(opened).toEqual([]);
		expect(line.value).toBe('');
		expect(screen.getByRole('status').textContent).toBe('“Fix it” was created in gordon: it waits in the backlog.');
	});

	it('clears the line when Gordon did not say in time, since saving it again could create it twice', async () => {
		const { opened, line } = mount({ state: 'waiting' });
		await save(line, 'Fix it');
		await settle(CREATE_POLL_LIMIT_MS + CREATE_POLL_MS);
		expect(opened).toEqual([]);
		expect(line.value).toBe('');
		expect(line.readOnly).toBe(false);
		expect(screen.getByRole('status').textContent).toBe(
			'“Fix it” is on its way to gordon, but Gordon has not said yet whether it created it: look on the board.'
		);
	});
});
