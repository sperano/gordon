import { describe, expect, it } from 'vitest';
import { planNowOffered, planningPending, savedIdea, type PlanningActivity, type PlanningState } from './planning';

const PLAN_AT = { requestedAt: '2026-12-06T10:00:00Z', updatedAt: '2026-12-06T10:00:00Z', baseRevision: 0 };
const planning = (state: PlanningState): PlanningActivity => ({ state, reason: null, ...PLAN_AT });

describe('savedIdea', () => {
	it.each<[PlanningState | null, boolean]>([
		[null, true],
		['SUPERSEDED', true],
		['WAITING_FOR_SESSION', false],
		['PLANNING', false],
		['NEEDS_YOUR_ANSWER', false],
		['PLAN_READY', false],
		['FAILED', false]
	])('planning %s is a saved idea: %s', (state, expected) => {
		expect(savedIdea(state ? planning(state) : null)).toBe(expected);
	});
});

describe('planningPending', () => {
	it.each<[PlanningState | null, boolean]>([
		[null, false],
		['WAITING_FOR_SESSION', true],
		['PLANNING', true],
		['NEEDS_YOUR_ANSWER', false],
		['PLAN_READY', false],
		['SUPERSEDED', false],
		['FAILED', false]
	])('planning %s is pending: %s', (state, expected) => {
		expect(planningPending(state ? planning(state) : undefined)).toBe(expected);
	});
});

describe('planNowOffered', () => {
	const idea = { status: 'BACKLOG' as const, mode: 'DO' as const, archived: false };

	const lane = { askLane: true };

	it('offers Plan on a backlog do task never planned, or whose request was superseded', () => {
		expect(planNowOffered(idea, null, lane)).toBe(true);
		expect(planNowOffered(idea, planning('SUPERSEDED'), lane)).toBe(true);
	});

	it('withholds Plan in a project with no ask lane, or while that is unknown', () => {
		expect(planNowOffered(idea, null, { askLane: false })).toBe(false);
		expect(planNowOffered(idea, null)).toBe(false);
	});

	it.each([
		['queued', { status: 'QUEUED' as const }],
		['waiting on the owner', { status: 'WAITING_ON_YOU' as const }],
		['an ops task', { mode: 'OPS' as const }],
		['an ask task', { mode: 'ASK' as const }],
		['archived', { archived: true }],
		['deleted', { deleted: true }],
		['awaiting the owner’s go', { awaitingApproval: true }]
	])('withholds Plan from a task %s', (_name, change) => {
		expect(planNowOffered({ ...idea, ...change }, null, lane)).toBe(false);
	});

	it.each<PlanningState>(['WAITING_FOR_SESSION', 'PLANNING', 'NEEDS_YOUR_ANSWER', 'PLAN_READY', 'FAILED'])(
		'withholds Plan while planning is %s',
		(state) => {
			expect(planNowOffered(idea, planning(state), lane)).toBe(false);
		}
	);

	it('withholds Plan once a plan is approved or a run was recorded', () => {
		expect(planNowOffered(idea, null, { ...lane, planApproved: true })).toBe(false);
		expect(planNowOffered(idea, null, { ...lane, hasRuns: true })).toBe(false);
		expect(planNowOffered(idea, null, { ...lane, planApproved: false, hasRuns: false })).toBe(true);
	});

	it('offers Plan on a task waiting on you whose only runs are moved runs, as Gordon plans it', () => {
		const moved = { ...idea, status: 'WAITING_ON_YOU' as const };
		expect(planNowOffered(moved, null, { ...lane, onlyMovedRuns: true })).toBe(true);
		expect(planNowOffered(moved, null, { ...lane, onlyMovedRuns: false })).toBe(false);
		expect(planNowOffered({ ...idea, status: 'QUEUED' }, null, { ...lane, onlyMovedRuns: true })).toBe(false);
	});
});
