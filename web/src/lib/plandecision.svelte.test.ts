import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Outcome } from './commands';
import { CommandTracker, type SentCommand } from './plandecision.svelte';

function sent(over: Partial<SentCommand> = {}): SentCommand {
	return { kind: 'plan', key: 'k1', duplicate: false, ...over };
}

const WAITING: Outcome = { state: 'waiting' };
const RECORDED: Outcome = { state: 'recorded' };
const REFUSED: Outcome = { state: 'refused', unchanged: false, reason: 'plan-changed' };

describe('CommandTracker', () => {
	const POLL_MS = 1_000;
	const LIMIT_MS = 3_000;

	beforeEach(() => {
		vi.useFakeTimers();
	});
	afterEach(() => {
		vi.useRealTimers();
	});

	it('only reads the page without an outcome reader', async () => {
		const t = new CommandTracker<SentCommand>();
		const onrecorded = vi.fn();
		t.track(sent(), undefined, POLL_MS, LIMIT_MS, onrecorded);
		await vi.advanceTimersByTimeAsync(LIMIT_MS + POLL_MS);
		expect(t.sent).toEqual(sent());
		expect(t.outcome).toEqual(WAITING);
		expect(onrecorded).not.toHaveBeenCalled();
	});

	it('calls onrecorded once the command is recorded', async () => {
		const t = new CommandTracker<SentCommand>();
		const onrecorded = vi.fn();
		t.track(sent(), async () => RECORDED, POLL_MS, LIMIT_MS, onrecorded);
		await vi.advanceTimersByTimeAsync(POLL_MS);
		expect(t.outcome).toEqual(RECORDED);
		expect(onrecorded).toHaveBeenCalledOnce();
	});

	it('shows a plan-changed refusal once read, without calling onrecorded', async () => {
		const t = new CommandTracker<SentCommand>();
		const onrecorded = vi.fn();
		t.track(sent(), async () => REFUSED, POLL_MS, LIMIT_MS, onrecorded);
		await vi.advanceTimersByTimeAsync(POLL_MS);
		expect(t.outcome).toEqual(REFUSED);
		expect(onrecorded).not.toHaveBeenCalled();
	});

	it('drops the answer of a command it no longer tracks', async () => {
		const t = new CommandTracker<SentCommand>();
		let answer: (o: Outcome) => void = () => undefined;
		t.track(sent(), () => new Promise((r) => (answer = r)), POLL_MS, LIMIT_MS, vi.fn());
		await vi.advanceTimersByTimeAsync(POLL_MS);
		const next = sent({ key: 'k2', kind: 'cancel' });
		t.track(next, undefined, POLL_MS, LIMIT_MS, vi.fn());
		answer(REFUSED);
		await vi.advanceTimersByTimeAsync(0);
		expect(t.sent).toBe(next);
		expect(t.outcome).toEqual(WAITING);
	});

	it('stops asking once cleared', async () => {
		const t = new CommandTracker<SentCommand>();
		const read = vi.fn(async () => WAITING);
		t.track(sent(), read, POLL_MS, LIMIT_MS, vi.fn());
		t.clear();
		await vi.advanceTimersByTimeAsync(LIMIT_MS);
		expect(read).not.toHaveBeenCalled();
		expect(t.sent).toBeUndefined();
	});

	it('tracks nothing once closed', () => {
		const t = new CommandTracker<SentCommand>();
		t.close();
		t.track(sent(), vi.fn(), POLL_MS, LIMIT_MS, vi.fn());
		expect(t.sent).toBeUndefined();
	});
});
