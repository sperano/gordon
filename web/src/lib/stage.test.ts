import { describe, expect, it } from 'vitest';
import type { PlanningState } from './planning';
import {
	elapsedLabel,
	firstOpenBlocker,
	liveTaskRun,
	stageOf,
	stageSteps,
	stepViewable,
	taskRuns,
	type Stage,
	type StageFacts,
	type StepState
} from './stage';
import type { TaskStatus } from './thread';

const NOW = Date.parse('2027-01-02T10:12:00Z');
const FINISHED = { family: 'task-implement', state: 'finished', createdAt: '2027-01-02T08:00:00Z' };
const LIVE = { family: 'task-implement', state: 'running', createdAt: '2027-01-02T10:00:00Z' };
const FOLLOWUP_LIVE = { family: 'task-followup', state: 'running', createdAt: '2027-01-02T09:00:00Z' };
const MOVED = { family: 'task-implement', state: 'finished', createdAt: '2027-01-02T07:00:00Z', moved: true };
const PLAN_RUN = { family: 'task-plan', state: 'running', createdAt: '2027-01-02T09:00:00Z' };
const PLAN = { revision: 2, shape: 'TASK' as const, keptAt: null };
const CHILDREN = { revision: 1, shape: 'CHILDREN' as const, keptAt: null };
const APPROVED_2 = { revision: 2 };
const APPROVED_1 = { revision: 1 };

function facts(over: Partial<StageFacts> = {}): StageFacts {
	return { status: 'BACKLOG', planning: null, plan: null, approval: null, runs: [], pullRequests: 0, ...over };
}

function planning(state: PlanningState, reason: string | null = null) {
	return { state, reason };
}

const PLANNING_STATES: PlanningState[] = ['WAITING_FOR_SESSION', 'PLANNING', 'NEEDS_YOUR_ANSWER', 'PLAN_READY', 'SUPERSEDED', 'FAILED'];
const PLANNINGS = [null, ...PLANNING_STATES.map((s) => planning(s)), planning('SUPERSEDED', 'kept'), planning('SUPERSEDED', 'cancelled')];
const PLANS: Pick<StageFacts, 'plan' | 'approval'>[] = [
	{ plan: null, approval: null },
	{ plan: PLAN, approval: null },
	{ plan: PLAN, approval: APPROVED_2 },
	{ plan: CHILDREN, approval: APPROVED_1 }
];
const RUNS = [[], [FINISHED], [LIVE], [PLAN_RUN]];

describe('stageOf', () => {
	// A closed, reviewed, queued or running task reads from its status alone.
	const BY_STATUS: [TaskStatus, string][] = [
		['DONE', 'DONE'],
		['WONT_DO', 'WONT_DO'],
		['REVIEW', 'REVIEW'],
		['READY_TO_MERGE', 'REVIEW'],
		['RUNNING', 'RUN'],
		['QUEUED', 'RUN']
	];
	it.each(BY_STATUS)('reads a %s task as %s whatever its planning, plan, runs and pull requests', (status, stage) => {
		for (const p of PLANNINGS) {
			for (const plan of PLANS) {
				for (const runs of RUNS) {
					for (const pullRequests of [0, 1]) {
						expect(stageOf(facts({ status, planning: p, ...plan, runs, pullRequests }))).toBe(stage);
					}
				}
			}
		}
	});

	// Backlog and waiting on you read the same, from what the task holds.
	const OPEN: [string, Partial<StageFacts>, string][] = [
		['nothing', {}, 'DRAFT'],
		['a pull request', { pullRequests: 1 }, 'REVIEW'],
		['a pull request and an open request', { pullRequests: 1, planning: planning('PLANNING') }, 'REVIEW'],
		['a request waiting for its Session', { planning: planning('WAITING_FOR_SESSION') }, 'PLAN'],
		['a request planning', { planning: planning('PLANNING') }, 'PLAN'],
		['a question', { planning: planning('NEEDS_YOUR_ANSWER') }, 'PLAN'],
		['a plan ready', { planning: planning('PLAN_READY'), plan: PLAN }, 'PLAN'],
		['a failed request', { planning: planning('FAILED') }, 'PLAN'],
		['a plan-run only, planning', { planning: planning('PLANNING'), runs: [PLAN_RUN] }, 'PLAN'],
		['a plan-run only', { runs: [PLAN_RUN] }, 'DRAFT'],
		['a superseded request', { planning: planning('SUPERSEDED') }, 'DRAFT'],
		['a cancelled request with its plan', { planning: planning('SUPERSEDED', 'cancelled'), plan: PLAN }, 'DRAFT'],
		['a kept plan undecided', { planning: planning('SUPERSEDED', 'kept'), plan: PLAN }, 'PLAN'],
		['a kept plan approved since', { planning: planning('SUPERSEDED', 'kept'), plan: PLAN, approval: APPROVED_2 }, 'DRAFT'],
		['a kept plan, an older revision approved', { planning: planning('SUPERSEDED', 'kept'), plan: PLAN, approval: APPROVED_1 }, 'PLAN'],
		['a kept request without a plan', { planning: planning('SUPERSEDED', 'kept') }, 'DRAFT'],
		['a finished run', { runs: [FINISHED] }, 'RUN'],
		['a live run', { runs: [LIVE] }, 'RUN'],
		['only a moved run', { runs: [MOVED] }, 'DRAFT'],
		['a moved run and a run in its project', { runs: [FINISHED, MOVED] }, 'RUN'],
		['a moved run and a planning state', { runs: [MOVED], planning: planning('PLAN_READY') }, 'PLAN'],
		['a run and a planning state', { runs: [FINISHED], planning: planning('PLAN_READY') }, 'RUN'],
		['a run and a kept plan', { runs: [FINISHED], planning: planning('SUPERSEDED', 'kept'), plan: PLAN }, 'RUN'],
		['an approved children plan', { plan: CHILDREN, approval: APPROVED_1 }, 'RUN'],
		['an unapproved children plan', { plan: CHILDREN }, 'DRAFT'],
		['an approved one-task plan, no run', { plan: PLAN, approval: APPROVED_2 }, 'DRAFT'],
		['a finished run and a pull request', { runs: [FINISHED], pullRequests: 2 }, 'REVIEW']
	];
	for (const status of ['BACKLOG', 'WAITING_ON_YOU'] as TaskStatus[]) {
		it.each(OPEN)(`reads a ${status} task with %s`, (_, over, stage) => {
			expect(stageOf(facts({ status, ...over }))).toBe(stage);
		});
	}
});

describe('taskRuns and liveTaskRun', () => {
	it('keeps only the runs of the task work, and finds the latest live one', () => {
		expect(taskRuns([PLAN_RUN, LIVE, FINISHED, MOVED])).toEqual([LIVE, FINISHED]);
		expect(liveTaskRun([PLAN_RUN, FINISHED])).toBeUndefined();
		expect(liveTaskRun([PLAN_RUN, FOLLOWUP_LIVE, LIVE])).toBe(FOLLOWUP_LIVE);
	});
});

describe('elapsedLabel', () => {
	it.each([
		[0, '<1 min'],
		[59_999, '<1 min'],
		[-5_000, '<1 min'],
		[NaN, '<1 min'],
		[60_000, '1 min'],
		[59 * 60_000, '59 min'],
		[60 * 60_000, '1 h'],
		[65 * 60_000, '1 h 5 min'],
		[125 * 60_000 + 30_000, '2 h 5 min']
	])('reads %s ms as %s', (ms, label) => {
		expect(elapsedLabel(ms)).toBe(label);
	});
});

/** The steps as [label, state, detail, tone] rows. */
function rows(f: StageFacts) {
	return stageSteps(f, NOW).map((s) => [s.stage, s.label, s.state, s.detail, s.tone]);
}

describe('stageSteps', () => {
	it('starts a draft at its first step, every other ahead', () => {
		expect(rows(facts())).toEqual([
			['DRAFT', 'Draft', 'current', '', 'accent'],
			['PLAN', 'Plan', 'upcoming', '', 'accent'],
			['RUN', 'Run', 'upcoming', '', 'accent'],
			['REVIEW', 'Review', 'upcoming', '', 'accent'],
			['DONE', 'Done', 'upcoming', '', 'accent']
		]);
	});

	it('shows a proposed plan by its revision, in the plan tone', () => {
		expect(rows(facts({ status: 'WAITING_ON_YOU', planning: planning('PLAN_READY'), plan: PLAN })).slice(0, 3)).toEqual([
			['DRAFT', 'Draft', 'done', '', 'accent'],
			['PLAN', 'Plan · v2', 'current', 'proposed', 'plan'],
			['RUN', 'Run', 'upcoming', '', 'accent']
		]);
	});

	it.each([
		['WAITING_FOR_SESSION', 'drafting…'],
		['PLANNING', 'drafting…'],
		['NEEDS_YOUR_ANSWER', 'question for you'],
		['FAILED', 'failed']
	] as [PlanningState, string][])('says a %s request is %s', (state, detail) => {
		const plan = stageSteps(facts({ planning: planning(state) }), NOW)[1];
		expect([plan.label, plan.state, plan.detail, plan.tone]).toEqual(['Plan', 'current', detail, 'plan']);
	});

	it('says a kept plan is kept for later', () => {
		const plan = stageSteps(facts({ planning: planning('SUPERSEDED', 'kept'), plan: PLAN }), NOW)[1];
		expect([plan.label, plan.state, plan.detail]).toEqual(['Plan · v2', 'current', 'kept for later']);
	});

	it('counts the live run and times it, the approved plan ticked', () => {
		expect(rows(facts({ status: 'RUNNING', plan: PLAN, approval: APPROVED_2, runs: [LIVE, FINISHED, PLAN_RUN] }))).toEqual([
			['DRAFT', 'Draft', 'done', '', 'accent'],
			['PLAN', 'Plan · v2 ✓', 'done', '', 'accent'],
			['RUN', 'Run 2 · 12 min', 'current', '', 'running'],
			['REVIEW', 'Review', 'upcoming', '', 'accent'],
			['DONE', 'Done', 'upcoming', '', 'accent']
		]);
	});

	it('skips the plan of a task run without one, and says a start is queued', () => {
		expect(rows(facts({ status: 'QUEUED' })).slice(0, 3)).toEqual([
			['DRAFT', 'Draft', 'done', '', 'accent'],
			['PLAN', 'Plan', 'skipped', '', 'accent'],
			['RUN', 'Run', 'current', 'queued', 'accent']
		]);
	});

	it('says which open blocker a queued start waits for', () => {
		expect(rows(facts({ status: 'QUEUED', waitingFor: 'Migrate first' }))[2]).toEqual([
			'RUN',
			'Run',
			'current',
			'starts when Migrate first is done',
			'accent'
		]);
	});

	it('names no blocker for a task that is not queued', () => {
		expect(rows(facts({ status: 'BACKLOG', runs: [FINISHED], waitingFor: 'Migrate first' }))[2][3]).toBe('');
	});

	it('names an ended run by its count, in the accent', () => {
		const run = stageSteps(facts({ status: 'WAITING_ON_YOU', runs: [FINISHED, FINISHED] }), NOW)[2];
		expect([run.label, run.state, run.detail, run.tone]).toEqual(['Run 2', 'current', '', 'accent']);
	});

	it('says an approved children plan runs through its subtasks', () => {
		expect(rows(facts({ plan: CHILDREN, approval: APPROVED_1 })).slice(1, 3)).toEqual([
			['PLAN', 'Plan · v1 ✓', 'done', '', 'accent'],
			['RUN', 'Run', 'current', 'subtasks', 'accent']
		]);
	});

	it('marks every step passed over by a task closed as done from its draft as skipped', () => {
		expect(rows(facts({ status: 'DONE' }))).toEqual([
			['DRAFT', 'Draft', 'done', '', 'accent'],
			['PLAN', 'Plan', 'skipped', '', 'accent'],
			['RUN', 'Run', 'skipped', '', 'accent'],
			['REVIEW', 'Review', 'skipped', '', 'accent'],
			['DONE', 'Done', 'current', '', 'success']
		]);
	});

	it('shows a reviewed task done with what it went through', () => {
		expect(rows(facts({ status: 'DONE', runs: [FINISHED], pullRequests: 1 })).map((r) => r[2])).toEqual([
			'done',
			'skipped',
			'done',
			'done',
			'current'
		]);
	});

	it("ends the stepper in Won't do for a task closed so", () => {
		expect(rows(facts({ status: 'WONT_DO', plan: PLAN }))).toEqual([
			['DRAFT', 'Draft', 'done', '', 'accent'],
			['PLAN', 'Plan · v2', 'done', '', 'accent'],
			['RUN', 'Run', 'skipped', '', 'accent'],
			['REVIEW', 'Review', 'skipped', '', 'accent'],
			['WONT_DO', "Won't do", 'current', '', 'closed']
		]);
	});

	it('puts a task in review at its Review step', () => {
		const steps = stageSteps(facts({ status: 'REVIEW', runs: [FINISHED], pullRequests: 1 }), NOW);
		expect(steps.map((s) => s.state)).toEqual(['done', 'skipped', 'done', 'current', 'upcoming']);
		expect(steps[3].tone).toBe('accent');
	});
});

describe('firstOpenBlocker', () => {
	const task = (id: string, status: TaskStatus) => ({ id, project: 'gordon', title: `T${id}`, status });

	it('is the open blocker with the lowest id, a settled one skipped', () => {
		expect(firstOpenBlocker([task('12', 'RUNNING'), task('3', 'DONE'), task('9', 'BACKLOG'), task('2', 'WONT_DO')])?.id).toBe('9');
	});

	it('compares ids as numbers, not text', () => {
		expect(firstOpenBlocker([task('10', 'QUEUED'), task('9', 'QUEUED')])?.id).toBe('9');
	});

	it('is undefined when every blocker is settled, or there is none', () => {
		expect(firstOpenBlocker([task('3', 'DONE')])).toBeUndefined();
		expect(firstOpenBlocker([])).toBeUndefined();
	});
});

describe('stepViewable', () => {
	const STAGES: Stage[] = ['DRAFT', 'PLAN', 'RUN', 'REVIEW', 'DONE', 'WONT_DO'];
	const STATES: StepState[] = ['done', 'skipped', 'current', 'upcoming'];

	it('opens only a Draft or Plan step that happened', () => {
		const viewable = STAGES.flatMap((stage) =>
			STATES.filter((state) => stepViewable({ stage, state })).map((state) => `${stage}:${state}`)
		);
		expect(viewable).toEqual(['DRAFT:done', 'PLAN:done']);
	});
});
