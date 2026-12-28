import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Outcome } from './commands';
import { PlanningCommandTracker, type SentPlanningCommand } from './planningdecision.svelte';

function sent(over: Partial<SentPlanningCommand> = {}): SentPlanningCommand {
	return { kind: 'cancel', key: 'k1', duplicate: false, ...over };
}

const WAITING: Outcome = { state: 'waiting' };
const RECORDED: Outcome = { state: 'recorded' };
const REFUSED: Outcome = { state: 'refused', unchanged: false, reason: 'no-planning' };

describe('PlanningCommandTracker', () => {
	const POLL_MS = 1_000;
	const LIMIT_MS = 3_000;

	beforeEach(() => {
		vi.useFakeTimers();
	});
	afterEach(() => {
		vi.useRealTimers();
	});

	it('only reads the page without an outcome reader', async () => {
		const t = new PlanningCommandTracker();
		const onrecorded = vi.fn();
		t.track(sent(), undefined, POLL_MS, LIMIT_MS, onrecorded);
		await vi.advanceTimersByTimeAsync(LIMIT_MS + POLL_MS);
		expect(t.sent).toEqual(sent());
		expect(t.outcome).toEqual(WAITING);
		expect(onrecorded).not.toHaveBeenCalled();
	});

	it('calls onrecorded once the command is recorded', async () => {
		const t = new PlanningCommandTracker();
		const onrecorded = vi.fn();
		t.track(sent({ kind: 'start-now' }), async () => RECORDED, POLL_MS, LIMIT_MS, onrecorded);
		await vi.advanceTimersByTimeAsync(POLL_MS);
		expect(t.outcome).toEqual(RECORDED);
		expect(onrecorded).toHaveBeenCalledOnce();
	});

	it('shows a refusal once read, without calling onrecorded', async () => {
		const t = new PlanningCommandTracker();
		const onrecorded = vi.fn();
		t.track(sent(), async () => REFUSED, POLL_MS, LIMIT_MS, onrecorded);
		await vi.advanceTimersByTimeAsync(POLL_MS);
		expect(t.outcome).toEqual(REFUSED);
		expect(onrecorded).not.toHaveBeenCalled();
	});

	it('drops the answer of a command it no longer tracks', async () => {
		const t = new PlanningCommandTracker();
		let answer: (o: Outcome) => void = () => undefined;
		t.track(sent(), () => new Promise((r) => (answer = r)), POLL_MS, LIMIT_MS, vi.fn());
		await vi.advanceTimersByTimeAsync(POLL_MS);
		const next = sent({ key: 'k2', kind: 'retry' });
		t.track(next, undefined, POLL_MS, LIMIT_MS, vi.fn());
		answer(REFUSED);
		await vi.advanceTimersByTimeAsync(0);
		expect(t.sent).toBe(next);
		expect(t.outcome).toEqual(WAITING);
	});

	it('stops asking once cleared', async () => {
		const t = new PlanningCommandTracker();
		const read = vi.fn(async () => WAITING);
		t.track(sent(), read, POLL_MS, LIMIT_MS, vi.fn());
		t.clear();
		await vi.advanceTimersByTimeAsync(LIMIT_MS);
		expect(read).not.toHaveBeenCalled();
		expect(t.sent).toBeUndefined();
	});

	it('tracks nothing once closed', () => {
		const t = new PlanningCommandTracker();
		t.close();
		t.track(sent(), vi.fn(), POLL_MS, LIMIT_MS, vi.fn());
		expect(t.sent).toBeUndefined();
	});
});
