import { describe, expect, it } from 'vitest';
import {
	planningCancellable,
	planningFailedText,
	planningInProgress,
	planningOutcomeText,
	planningStamp,
	planFinishing,
	planRevisionAwaited,
	type PlanningState
} from './planning';

describe('planningInProgress', () => {
	it.each<[PlanningState, boolean]>([
		['WAITING_FOR_SESSION', true],
		['PLANNING', true],
		['NEEDS_YOUR_ANSWER', true],
		['PLAN_READY', true],
		['SUPERSEDED', false],
		['FAILED', false]
	])('%s is in progress: %s', (state, expected) => {
		expect(planningInProgress(state)).toBe(expected);
	});
});

describe('planningCancellable', () => {
	it.each<[PlanningState, boolean]>([
		['WAITING_FOR_SESSION', true],
		['PLANNING', true],
		['NEEDS_YOUR_ANSWER', true],
		['PLAN_READY', false],
		['SUPERSEDED', false],
		['FAILED', false]
	])('%s is cancellable: %s', (state, expected) => {
		expect(planningCancellable(state)).toBe(expected);
	});
});

describe('planRevisionAwaited and planFinishing', () => {
	const request = (state: PlanningState, baseRevision: number) => ({
		state,
		reason: null,
		requestedAt: '2026-12-30T00:00:00Z',
		updatedAt: '2026-12-30T00:00:00Z',
		baseRevision
	});

	it.each<[PlanningState, boolean]>([
		['WAITING_FOR_SESSION', true],
		['PLANNING', true],
		['NEEDS_YOUR_ANSWER', true],
		['PLAN_READY', false],
		['SUPERSEDED', false],
		['FAILED', false]
	])('a request made on the revision shown, %s, awaits a revision: %s', (state, expected) => {
		expect(planRevisionAwaited(request(state, 1), 1)).toBe(expected);
		expect(planFinishing(request(state, 1), 1)).toBe(false);
	});

	it.each<[PlanningState, boolean]>([
		['WAITING_FOR_SESSION', true],
		['PLANNING', true],
		['NEEDS_YOUR_ANSWER', true],
		['PLAN_READY', false],
		['SUPERSEDED', false],
		['FAILED', false]
	])('a fresh plan-now that already proposed revision 1, %s, is finishing: %s', (state, expected) => {
		expect(planRevisionAwaited(request(state, 0), 1)).toBe(false);
		expect(planFinishing(request(state, 0), 1)).toBe(expected);
	});

	it('awaits a revision when the shown revision is older than the base', () => {
		expect(planRevisionAwaited(request('PLANNING', 2), 1)).toBe(true);
		expect(planFinishing(request('PLANNING', 2), 1)).toBe(false);
	});

	it('awaits nothing without a planning request', () => {
		expect(planRevisionAwaited(null, 1)).toBe(false);
		expect(planRevisionAwaited(undefined, 1)).toBe(false);
		expect(planFinishing(null, 1)).toBe(false);
		expect(planFinishing(undefined, 1)).toBe(false);
	});
});

describe('planningStamp', () => {
	const at = { reason: null, requestedAt: '2026-12-30T00:00:00Z', updatedAt: '2026-12-30T00:01:00Z', baseRevision: 0 };

	it('names the state and both times', () => {
		expect(planningStamp({ state: 'PLANNING', ...at })).toBe('PLANNING|2026-12-30T00:00:00Z|2026-12-30T00:01:00Z');
	});

	it('is null without a planning request', () => {
		expect(planningStamp(null)).toBeNull();
		expect(planningStamp(undefined)).toBeNull();
	});
});

describe('planningFailedText', () => {
	it('reads session-unavailable and turn-ended in words', () => {
		expect(planningFailedText('session-unavailable')).toBe('The project Session is unavailable.');
		expect(planningFailedText('turn-ended')).toBe("The project Session's turn ended without finishing.");
	});

	it("reads a plan run's run-refused, run-failed and run-gone in words", () => {
		expect(planningFailedText('run-refused')).toBe('Its plan run could not be started.');
		expect(planningFailedText('run-failed')).toBe('Its plan run failed.');
		expect(planningFailedText('run-gone')).toBe('Its plan run was stopped before it finished.');
	});

	it('falls back to the bare reason, or a generic text without one', () => {
		expect(planningFailedText('something-else')).toBe('something-else');
		expect(planningFailedText(null)).toBe('The project Session could not be reached.');
	});
});

describe('planningOutcomeText', () => {
	it('reads a refusal or a failure through notDoneText', () => {
		expect(planningOutcomeText({ state: 'refused', unchanged: false, reason: 'no-planning' })).toBe('refused: no-planning');
		expect(planningOutcomeText({ state: 'failed', reason: 'state-unavailable: down' })).toBe('failed: state-unavailable: down');
	});

	it('is blank while waiting, recorded or unknown', () => {
		expect(planningOutcomeText({ state: 'waiting' })).toBe('');
		expect(planningOutcomeText({ state: 'recorded' })).toBe('');
		expect(planningOutcomeText({ state: 'unknown' })).toBe('');
	});
});
