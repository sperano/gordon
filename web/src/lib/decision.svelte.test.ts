import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Outcome } from './commands';
import { DecisionTracker, decisionView, didNothing, type SentDecision } from './decision.svelte';

function sent(over: Partial<SentDecision> = {}): SentDecision {
	return { decision: 'approve', task: '3', key: 'k1', proposals: ['8'], duplicate: false, ...over };
}

const WAITING: Outcome = { state: 'waiting' };
const RECORDED: Outcome = { state: 'recorded' };
const REFUSED: Outcome = { state: 'refused', unchanged: false, reason: 'task-done' };

describe('decisionView', () => {
	it.each([
		[sent(), 'Go for 1 proposal sent: waiting for Gordon to apply it.'],
		[sent({ decision: 'reject', proposals: ['1', '2'] }), 'No-go for 2 proposals sent: waiting for Gordon to apply it.'],
		[sent({ proposals: [], duplicate: true }), 'Go for every proposal was already sent: waiting for Gordon to apply it.'],
		[sent({ decision: 'start', proposals: ['1', '2'] }), 'Go and start for 2 proposals sent: waiting for Gordon to apply it.']
	])('says a decision still waiting is sent', (d, text) => {
		expect(decisionView(d, WAITING, false)).toEqual({ text, tone: 'info', role: 'status' });
	});

	it.each([
		[sent(), RECORDED, false, '1 proposal approved.'],
		[sent({ decision: 'reject', proposals: ['1', '2'] }), WAITING, true, '2 proposals rejected.'],
		[sent({ proposals: [] }), { state: 'unknown' } as Outcome, true, 'Every proposal approved.'],
		[sent({ decision: 'start' }), RECORDED, false, '1 proposal approved and the chain started.']
	])('says a decision applied by its command or the page', (d, outcome, applied, text) => {
		expect(decisionView(d, outcome, applied)).toEqual({ text, tone: 'success', role: 'status' });
	});

	it('puts a refusal before what the page shows', () => {
		expect(decisionView(sent(), REFUSED, true)).toEqual({
			text: 'Go for 1 proposal refused: task-done.',
			tone: 'danger',
			role: 'alert'
		});
	});

	it('says why a go and start was refused', () => {
		const live: Outcome = { state: 'refused', unchanged: false, reason: 'run-active' };
		expect(decisionView(sent({ decision: 'start' }), live, false)).toEqual({
			text: 'Go and start for 1 proposal refused: run-active.',
			tone: 'danger',
			role: 'alert'
		});
	});

	it('says a decision that changed nothing quietly', () => {
		const unchanged: Outcome = { state: 'refused', unchanged: true, reason: 'proposals-decided' };
		expect(decisionView(sent(), unchanged, false)).toEqual({
			text: 'Go for 1 proposal changed nothing: proposals-decided.',
			tone: 'neutral',
			role: 'status'
		});
	});

	it('says a failure', () => {
		expect(decisionView(sent(), { state: 'failed', reason: 'dead-lettered' }, false)).toEqual({
			text: 'Go for 1 proposal failed: dead-lettered.',
			tone: 'danger',
			role: 'alert'
		});
	});

	it('says an unknown outcome', () => {
		expect(decisionView(sent(), { state: 'unknown' }, false)).toEqual({
			text: 'Go for 1 proposal sent, but Gordon has not said what became of it: look at the task.',
			tone: 'neutral',
			role: 'status'
		});
	});
});

describe('didNothing', () => {
	it.each([
		[WAITING, false],
		[RECORDED, false],
		[{ state: 'unknown' } as Outcome, false],
		[REFUSED, true],
		[{ state: 'failed', reason: 'x' } as Outcome, true]
	])('%o', (o, want) => {
		expect(didNothing(o)).toBe(want);
	});
});

describe('DecisionTracker', () => {
	const POLL_MS = 1_000;
	const LIMIT_MS = 3_000;

	beforeEach(() => {
		vi.useFakeTimers();
	});
	afterEach(() => {
		vi.useRealTimers();
	});

	it('only reads the page without an outcome reader', async () => {
		const t = new DecisionTracker();
		const onrecorded = vi.fn();
		t.track(sent(), undefined, POLL_MS, LIMIT_MS, onrecorded);
		await vi.advanceTimersByTimeAsync(LIMIT_MS + POLL_MS);
		expect(t.sent).toEqual(sent());
		expect(t.outcome).toEqual(WAITING);
		expect(onrecorded).not.toHaveBeenCalled();
	});

	it('calls onrecorded once the command is recorded', async () => {
		const t = new DecisionTracker();
		const onrecorded = vi.fn();
		t.track(sent(), async () => RECORDED, POLL_MS, LIMIT_MS, onrecorded);
		await vi.advanceTimersByTimeAsync(POLL_MS);
		expect(t.outcome).toEqual(RECORDED);
		expect(onrecorded).toHaveBeenCalledOnce();
	});

	it('drops the answer of a decision it no longer tracks', async () => {
		const t = new DecisionTracker();
		let answer: (o: Outcome) => void = () => undefined;
		t.track(sent(), () => new Promise((r) => (answer = r)), POLL_MS, LIMIT_MS, vi.fn());
		await vi.advanceTimersByTimeAsync(POLL_MS);
		const next = sent({ key: 'k2' });
		t.track(next, undefined, POLL_MS, LIMIT_MS, vi.fn());
		answer(REFUSED);
		await vi.advanceTimersByTimeAsync(0);
		expect(t.sent).toBe(next);
		expect(t.outcome).toEqual(WAITING);
	});

	it('stops asking once cleared', async () => {
		const t = new DecisionTracker();
		const read = vi.fn(async () => WAITING);
		t.track(sent(), read, POLL_MS, LIMIT_MS, vi.fn());
		t.clear();
		await vi.advanceTimersByTimeAsync(LIMIT_MS);
		expect(read).not.toHaveBeenCalled();
		expect(t.sent).toBeUndefined();
	});

	it('stops asking once closed while polling', async () => {
		const t = new DecisionTracker();
		const read = vi.fn(async () => WAITING);
		t.track(sent(), read, POLL_MS, LIMIT_MS, vi.fn());
		await vi.advanceTimersByTimeAsync(POLL_MS);
		expect(read).toHaveBeenCalledOnce();
		t.close();
		await vi.advanceTimersByTimeAsync(LIMIT_MS);
		expect(read).toHaveBeenCalledOnce();
		expect(t.sent).toBeUndefined();
	});

	it('starts no poll once closed', async () => {
		const t = new DecisionTracker();
		const read = vi.fn(async () => RECORDED);
		const onrecorded = vi.fn();
		t.close();
		t.track(sent(), read, POLL_MS, LIMIT_MS, onrecorded);
		await vi.advanceTimersByTimeAsync(LIMIT_MS);
		expect(read).not.toHaveBeenCalled();
		expect(onrecorded).not.toHaveBeenCalled();
		expect(t.sent).toBeUndefined();
	});
});
