import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { tick } from 'svelte';
import { describe, expect, it } from 'vitest';
import SnoozeControl from './SnoozeControl.svelte';
import { DEFAULT_SNOOZE_DAYS, type SnoozeApi, type SnoozeChoice, type SnoozeState } from './snooze';
import { thread } from './thread.fixture';

/** An API recording each call, answering answer (or failing with fail). */
function api(answer: SnoozeState, calls: unknown[], fail?: string): SnoozeApi {
	return {
		snooze: async (id: string, choice: SnoozeChoice) => {
			calls.push(['snooze', id, choice]);
			if (fail) throw new Error(fail);
			return answer;
		},
		unsnooze: async (id: string) => {
			calls.push(['unsnooze', id]);
			return answer;
		}
	};
}

const answer: SnoozeState = { id: '1', snoozedUntil: '2026-12-15T12:00:00Z', snoozedUntilUnblocked: false, openBlockers: 0 };

function setup(over: Partial<ReturnType<typeof thread>['task']> = {}, fail?: string) {
	const calls: unknown[] = [];
	const changes: SnoozeState[] = [];
	const task = { ...thread().task, status: 'WAITING_ON_YOU' as const, ...over };
	render(SnoozeControl, { task, api: api(answer, calls, fail), onchange: (s: SnoozeState) => changes.push(s) });
	return { calls, changes };
}

describe('SnoozeControl', () => {
	it('snoozes for five days and passes the answer on', async () => {
		const { calls, changes } = setup();
		await fireEvent.click(screen.getByRole('button', { name: `Snooze ${DEFAULT_SNOOZE_DAYS} days` }));
		await Promise.resolve();
		expect(calls).toEqual([['snooze', '1', { days: 5 }]]);
		expect(changes).toEqual([answer]);
	});

	it('offers a dated snooze only once a date is picked, and snoozes until it', async () => {
		const { calls } = setup();
		expect(screen.queryByRole('button', { name: 'Snooze until' })).toBeNull();
		await fireEvent.input(screen.getByLabelText('Snooze until'), { target: { value: '2027-01-04' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Snooze until' }));
		expect(calls).toEqual([['snooze', '1', { until: new Date(2027, 0, 4).toISOString() }]]);
	});

	it('moves focus to the date field once a dated snooze clears it', async () => {
		setup();
		const field = screen.getByLabelText('Snooze until') as HTMLInputElement;
		await fireEvent.input(field, { target: { value: '2027-01-04' } });
		const button = screen.getByRole('button', { name: 'Snooze until' });
		button.focus();
		await fireEvent.click(button);
		await waitFor(() => expect(document.activeElement).toBe(field));
		expect(field.value).toBe('');
		expect(screen.queryByRole('button', { name: 'Snooze until' })).toBeNull();
	});

	it('leaves focus where the user moved it while a dated snooze was under way', async () => {
		let resolve: (s: SnoozeState) => void = () => {};
		const changes: SnoozeState[] = [];
		const slow: SnoozeApi = {
			snooze: () => new Promise((r) => (resolve = r)),
			unsnooze: async () => answer
		};
		const task = { ...thread().task, status: 'WAITING_ON_YOU' as const };
		render(SnoozeControl, { task, api: slow, onchange: (s: SnoozeState) => changes.push(s) });
		const outside = document.createElement('button');
		document.body.append(outside);
		try {
			const field = screen.getByLabelText('Snooze until') as HTMLInputElement;
			await fireEvent.input(field, { target: { value: '2027-01-04' } });
			const button = screen.getByRole('button', { name: 'Snooze until' });
			button.focus();
			await fireEvent.click(button);
			outside.focus();
			resolve(answer);
			await waitFor(() => expect(screen.queryByRole('button', { name: 'Snooze until' })).toBeNull());
			await tick();
			expect(changes).toEqual([answer]);
			expect(field.value).toBe('');
			expect(document.activeElement).toBe(outside);
		} finally {
			outside.remove();
		}
	});

	it('keeps the dated snooze and its focus when the snooze is refused', async () => {
		setup({}, 'a snooze must end in the future');
		const field = screen.getByLabelText('Snooze until') as HTMLInputElement;
		await fireEvent.input(field, { target: { value: '2027-01-04' } });
		const button = screen.getByRole('button', { name: 'Snooze until' });
		button.focus();
		await fireEvent.click(button);
		expect((await screen.findByRole('alert')).textContent).toBe('a snooze must end in the future');
		expect(field.value).toBe('2027-01-04');
		expect(document.activeElement).toBe(button);
	});

	it('takes the dated snooze away again once the date is cleared', async () => {
		setup();
		const field = screen.getByLabelText('Snooze until');
		await fireEvent.input(field, { target: { value: '2027-01-04' } });
		expect(screen.getByRole('button', { name: 'Snooze until' })).toBeTruthy();
		await fireEvent.input(field, { target: { value: '' } });
		expect(screen.queryByRole('button', { name: 'Snooze until' })).toBeNull();
	});

	it('offers until unblocked only while an open task blocks it and no such snooze holds', async () => {
		setup({ openBlockers: 0 });
		expect(screen.queryByRole('button', { name: 'Snooze until unblocked' })).toBeNull();
		document.body.innerHTML = '';
		setup({ openBlockers: 1, snoozedUntilUnblocked: true });
		expect(screen.queryByRole('button', { name: 'Snooze until unblocked' })).toBeNull();
		document.body.innerHTML = '';
		const { calls } = setup({ openBlockers: 1 });
		await fireEvent.click(screen.getByRole('button', { name: 'Snooze until unblocked' }));
		expect(calls).toEqual([['snooze', '1', { untilUnblocked: true }]]);
	});

	it('ends a snooze in force, and offers no end without one', async () => {
		setup();
		expect(screen.queryByRole('button', { name: 'Unsnooze' })).toBeNull();
		document.body.innerHTML = '';
		const { calls } = setup({ snoozedUntil: '2026-12-15T12:00:00Z' });
		await fireEvent.click(screen.getByRole('button', { name: 'Unsnooze' }));
		expect(calls).toEqual([['unsnooze', '1']]);
	});

	it('shows a refusal and passes nothing on', async () => {
		const { changes } = setup({}, 'a snooze must end in the future');
		await fireEvent.click(screen.getByRole('button', { name: `Snooze ${DEFAULT_SNOOZE_DAYS} days` }));
		expect((await screen.findByRole('alert')).textContent).toBe('a snooze must end in the future');
		expect(changes).toEqual([]);
	});
});
