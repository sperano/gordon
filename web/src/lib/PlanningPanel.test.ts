import { fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import PlanningPanel from './PlanningPanel.svelte';
import type { Receipt } from './commands';
import type { PlanningActivity } from './planning';

function receipt(command: string, duplicate = false): Receipt {
	return { task: '1', command, duplicate };
}

function activity(over: Partial<PlanningActivity> = {}): PlanningActivity {
	return {
		state: 'PLANNING',
		reason: null,
		requestedAt: '2026-01-01T00:00:00Z',
		updatedAt: '2026-01-01T00:01:00Z',
		...over
	};
}

function base(over: Record<string, unknown> = {}) {
	return {
		id: '1',
		archived: false,
		planning: activity(),
		newKey: () => 'key-1',
		ondecided: vi.fn(),
		...over
	};
}

describe('PlanningPanel', () => {
	afterEach(() => {
		vi.useRealTimers();
	});

	it('renders nothing without a planning request', () => {
		const { container } = render(PlanningPanel, base({ planning: null }));
		expect(container.querySelector('.surface')).toBeNull();
	});

	it('renders nothing once the request was superseded', () => {
		const { container } = render(PlanningPanel, base({ planning: activity({ state: 'SUPERSEDED', reason: 'approved' }) }));
		expect(container.querySelector('.surface')).toBeNull();
	});

	it.each<[PlanningActivity['state'], string]>([
		['WAITING_FOR_SESSION', 'Waiting for project Session'],
		['PLANNING', 'Planning'],
		['NEEDS_YOUR_ANSWER', 'Needs your answer'],
		['PLAN_READY', 'Plan ready']
	])('highlights %s as the current step', (state, label) => {
		render(PlanningPanel, base({ planning: activity({ state }) }));
		const steps = screen.getAllByRole('listitem');
		const current = steps.find((li) => li.classList.contains('current'));
		expect(current?.textContent).toBe(label);
		expect(current?.getAttribute('aria-current')).toBe('step');
	});

	it('shows every step in order', () => {
		render(PlanningPanel, base());
		expect(screen.getAllByRole('listitem').map((li) => li.textContent)).toEqual([
			'Waiting for project Session',
			'Planning',
			'Needs your answer',
			'Plan ready'
		]);
	});

	it('cancels planning and shows the recorded outcome', async () => {
		vi.useFakeTimers();
		const cancelPlanning = vi.fn(async () => receipt('cancel-planning'));
		const outcome = vi.fn(async () => ({ state: 'recorded' as const }));
		const ondecided = vi.fn();
		render(PlanningPanel, base({ cancelPlanning, outcome, ondecided, pollMs: 1000, pollLimitMs: 3000 }));
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel planning' }));
		expect(cancelPlanning).toHaveBeenCalledWith('1', 'key-1');
		await vi.advanceTimersByTimeAsync(1000);
		expect(screen.getByText('Planning cancelled.')).toBeTruthy();
		expect(ondecided).toHaveBeenCalled();
	});

	it('shows a refusal in place, without an optimistic move', async () => {
		vi.useFakeTimers();
		const cancelPlanning = vi.fn(async () => receipt('cancel-planning'));
		const outcome = vi.fn(async () => ({ state: 'refused' as const, unchanged: false, reason: 'no-planning' }));
		render(PlanningPanel, base({ cancelPlanning, outcome, pollMs: 1000, pollLimitMs: 3000 }));
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel planning' }));
		await vi.advanceTimersByTimeAsync(1000);
		const alert = screen.getByRole('alert');
		expect(alert.textContent).toBe('refused: no-planning');
		expect(screen.getAllByRole('listitem').length).toBe(4);
	});

	it('disables Cancel planning while archived, or without the command', () => {
		const { rerender } = render(PlanningPanel, base({ archived: true, cancelPlanning: vi.fn() }));
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Cancel planning' }).disabled).toBe(true);
		rerender(base({ archived: false, cancelPlanning: undefined }));
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Cancel planning' }).disabled).toBe(true);
	});

	it('shows why a request failed, with Retry, Keep for later and Start Now, each explained', () => {
		render(PlanningPanel, base({ planning: activity({ state: 'FAILED', reason: 'session-unavailable' }) }));
		expect(screen.getByRole('alert').textContent).toBe('The project Session is unavailable.');
		expect(screen.getByText(/Retry asks the same project Session again/)).toBeTruthy();
		expect(screen.getByRole('button', { name: 'Retry' })).toBeTruthy();
		expect(screen.getByRole('button', { name: 'Keep for later' })).toBeTruthy();
		expect(screen.getByRole('button', { name: 'Start Now' })).toBeTruthy();
		expect(screen.queryByRole('listitem')).toBeNull();
	});

	it('retries the same request', async () => {
		const retry = vi.fn(async () => receipt('plan-now'));
		render(PlanningPanel, base({ planning: activity({ state: 'FAILED', reason: 'turn-ended' }), retry }));
		await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
		expect(retry).toHaveBeenCalledWith('1', 'key-1');
	});

	it('starts the task now instead of waiting on a plan', async () => {
		const startTask = vi.fn(async () => receipt('start-task'));
		render(PlanningPanel, base({ planning: activity({ state: 'FAILED', reason: 'turn-ended' }), startTask }));
		await fireEvent.click(screen.getByRole('button', { name: 'Start Now' }));
		expect(startTask).toHaveBeenCalledWith('1', 'key-1');
	});

	it('keeps the request for later without sending anything, and hides the panel', async () => {
		const retry = vi.fn();
		const startTask = vi.fn();
		const cancelPlanning = vi.fn();
		render(PlanningPanel, base({ planning: activity({ state: 'FAILED', reason: 'turn-ended' }), retry, startTask, cancelPlanning }));
		await fireEvent.click(screen.getByRole('button', { name: 'Keep for later' }));
		expect(retry).not.toHaveBeenCalled();
		expect(startTask).not.toHaveBeenCalled();
		expect(cancelPlanning).not.toHaveBeenCalled();
		expect(screen.queryByRole('heading', { name: 'Planning' })).toBeNull();
	});
});
