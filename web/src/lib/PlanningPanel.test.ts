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

	it.each<PlanningActivity['state']>(['WAITING_FOR_SESSION', 'PLANNING', 'NEEDS_YOUR_ANSWER'])(
		'offers Cancel planning while %s',
		(state) => {
			render(PlanningPanel, base({ planning: activity({ state }), cancelPlanning: vi.fn() }));
			expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Cancel planning' }).disabled).toBe(false);
		}
	);

	it('hides Cancel planning once the plan is ready', () => {
		render(PlanningPanel, base({ planning: activity({ state: 'PLAN_READY' }), cancelPlanning: vi.fn() }));
		expect(screen.queryByRole('button', { name: 'Cancel planning' })).toBeNull();
		expect(screen.getAllByRole('listitem').map((li) => li.textContent)).toContain('Plan ready');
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

	it('keeps a failed request for later with cancelPlanning, sending nothing else, and shows the recorded outcome', async () => {
		vi.useFakeTimers();
		const retry = vi.fn();
		const startTask = vi.fn();
		const cancelPlanning = vi.fn(async () => receipt('cancel-planning'));
		const outcome = vi.fn(async () => ({ state: 'recorded' as const }));
		const ondecided = vi.fn();
		const failed = activity({ state: 'FAILED', reason: 'turn-ended' });
		const props = { retry, startTask, cancelPlanning, outcome, ondecided, pollMs: 1000, pollLimitMs: 3000 };
		const { rerender } = render(PlanningPanel, base({ planning: failed, ...props }));
		await fireEvent.click(screen.getByRole('button', { name: 'Keep for later' }));
		expect(cancelPlanning).toHaveBeenCalledWith('1', 'key-1');
		expect(retry).not.toHaveBeenCalled();
		expect(startTask).not.toHaveBeenCalled();
		await vi.advanceTimersByTimeAsync(1000);
		expect(screen.getByRole('status').textContent).toBe('Kept for later: the task stays in the backlog.');
		expect(ondecided).toHaveBeenCalled();
		rerender(base({ planning: { ...failed, state: 'SUPERSEDED', reason: 'cancelled' }, ...props }));
		expect(screen.queryByRole('heading', { name: 'Planning' })).toBeNull();
	});

	it("shows Keep for later's refusal in place, the failed request still shown", async () => {
		vi.useFakeTimers();
		const cancelPlanning = vi.fn(async () => receipt('cancel-planning'));
		const outcome = vi.fn(async () => ({ state: 'refused' as const, unchanged: false, reason: 'no-planning' }));
		render(
			PlanningPanel,
			base({ planning: activity({ state: 'FAILED', reason: 'turn-ended' }), cancelPlanning, outcome, pollMs: 1000, pollLimitMs: 3000 })
		);
		await fireEvent.click(screen.getByRole('button', { name: 'Keep for later' }));
		await vi.advanceTimersByTimeAsync(1000);
		expect(screen.getAllByRole('alert').map((a) => a.textContent)).toEqual([
			"The project Session's turn ended without finishing.",
			'refused: no-planning'
		]);
	});

	it('disables Keep for later without the cancelPlanning command', () => {
		render(PlanningPanel, base({ planning: activity({ state: 'FAILED', reason: 'turn-ended' }) }));
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Keep for later' }).disabled).toBe(true);
	});

	it('offers Retry, Keep for later and Start Now again once the retried request fails too', async () => {
		vi.useFakeTimers();
		const retry = vi.fn(async () => receipt('plan-now'));
		const startTask = vi.fn();
		const cancelPlanning = vi.fn();
		const outcome = vi.fn(async () => ({ state: 'recorded' as const }));
		const ondecided = vi.fn();
		const props = () => ({ retry, startTask, cancelPlanning, outcome, ondecided, pollMs: 1000, pollLimitMs: 3000 });
		const { rerender } = render(
			PlanningPanel,
			base({ planning: activity({ state: 'FAILED', reason: 'turn-ended', requestedAt: '2026-01-01T00:00:00Z' }), ...props() })
		);
		await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
		await vi.advanceTimersByTimeAsync(1000);
		expect(screen.getByText('Sent: the project Session will try again.')).toBeTruthy();
		expect(ondecided).toHaveBeenCalled();
		rerender(
			base({ planning: activity({ state: 'FAILED', reason: 'session-unavailable', requestedAt: '2026-01-02T00:00:00Z' }), ...props() })
		);
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Retry' }).disabled).toBe(false);
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Keep for later' }).disabled).toBe(false);
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Start Now' }).disabled).toBe(false);
	});

	it('keeps showing the retry confirmation when its own reload immediately moves planning to the fresh request', async () => {
		vi.useFakeTimers();
		const retry = vi.fn(async () => receipt('plan-now'));
		const cancelPlanning = vi.fn();
		const outcome = vi.fn(async () => ({ state: 'recorded' as const }));
		const { rerender } = render(
			PlanningPanel,
			base({
				planning: activity({ state: 'FAILED', reason: 'turn-ended', requestedAt: '2026-01-01T00:00:00Z' }),
				retry,
				cancelPlanning,
				outcome,
				pollMs: 1000,
				pollLimitMs: 3000,
				// Stands in for the real page: ondecided's reload lands before anything else renders,
				// handing the panel the retried request's own fresh requestedAt right away.
				ondecided: () =>
					rerender(
						base({
							planning: activity({ state: 'WAITING_FOR_SESSION', requestedAt: '2026-01-02T00:00:00Z' }),
							retry,
							cancelPlanning,
							outcome,
							pollMs: 1000,
							pollLimitMs: 3000
						})
					)
			})
		);
		await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
		await vi.advanceTimersByTimeAsync(1000);
		expect(screen.getByText('Sent: the project Session will try again.')).toBeTruthy();
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Cancel planning' }).disabled).toBe(false);
	});

	it('shows a new request of its own, not the stale cancelled line, after Plan Now follows a cancel', async () => {
		vi.useFakeTimers();
		const cancelPlanning = vi.fn(async () => receipt('cancel-planning'));
		const outcome = vi.fn(async () => ({ state: 'recorded' as const }));
		const props = () => ({ cancelPlanning, outcome, pollMs: 1000, pollLimitMs: 3000 });
		const { rerender } = render(
			PlanningPanel,
			base({ planning: activity({ state: 'PLANNING', requestedAt: '2026-01-01T00:00:00Z' }), ...props() })
		);
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel planning' }));
		await vi.advanceTimersByTimeAsync(1000);
		expect(screen.getByText('Planning cancelled.')).toBeTruthy();
		rerender(
			base({ planning: activity({ state: 'WAITING_FOR_SESSION', requestedAt: '2026-01-02T00:00:00Z' }), ...props() })
		);
		expect(screen.queryByText('Planning cancelled.')).toBeNull();
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Cancel planning' }).disabled).toBe(false);
	});

	it('sends a planning command only once while the first is still in flight', async () => {
		let resolveReceipt!: (r: Receipt) => void;
		const cancelPlanning = vi.fn(() => new Promise<Receipt>((resolve) => (resolveReceipt = resolve)));
		render(PlanningPanel, base({ cancelPlanning }));
		const button = screen.getByRole('button', { name: 'Cancel planning' });
		await fireEvent.click(button);
		await fireEvent.click(button);
		expect(cancelPlanning).toHaveBeenCalledTimes(1);
		resolveReceipt(receipt('cancel-planning'));
	});

	it('shows the error line and re-enables the button once a command is rejected', async () => {
		const cancelPlanning = vi.fn(async () => {
			throw new Error('down');
		});
		render(PlanningPanel, base({ cancelPlanning }));
		const button = screen.getByRole<HTMLButtonElement>('button', { name: 'Cancel planning' });
		await fireEvent.click(button);
		expect(screen.getByRole('alert').textContent).toBe('Could not send the command: down');
		expect(button.disabled).toBe(false);
	});

	it('shows Sending… before a command’s outcome is read', async () => {
		const retry = vi.fn(async () => receipt('plan-now'));
		const outcome = vi.fn(async () => ({ state: 'waiting' as const }));
		render(PlanningPanel, base({ planning: activity({ state: 'FAILED', reason: 'turn-ended' }), retry, outcome }));
		await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
		expect(screen.getByRole('status').textContent).toBe('Sending…');
	});

	it('shows Starting… once a Start Now is recorded', async () => {
		vi.useFakeTimers();
		const startTask = vi.fn(async () => receipt('start-task'));
		const outcome = vi.fn(async () => ({ state: 'recorded' as const }));
		render(
			PlanningPanel,
			base({ planning: activity({ state: 'FAILED', reason: 'turn-ended' }), startTask, outcome, pollMs: 1000, pollLimitMs: 3000 })
		);
		await fireEvent.click(screen.getByRole('button', { name: 'Start Now' }));
		await vi.advanceTimersByTimeAsync(1000);
		expect(screen.getByText('Starting…')).toBeTruthy();
	});

	it('shows the unknown-outcome line once Gordon has not said what became of the command', async () => {
		vi.useFakeTimers();
		const cancelPlanning = vi.fn(async () => receipt('cancel-planning'));
		const outcome = vi.fn(async () => ({ state: 'waiting' as const }));
		render(PlanningPanel, base({ cancelPlanning, outcome, pollMs: 1000, pollLimitMs: 1000 }));
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel planning' }));
		await vi.advanceTimersByTimeAsync(1000);
		expect(screen.getByText('Sent, but Gordon has not said what became of it: look at the task.')).toBeTruthy();
	});
});
