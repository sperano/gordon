// The task page's stage stepper: where a task stands on Draft, Plan,
// Run, Review, Done (or Won't do), derived only from what the task query
// already reads (its status, its planning request, its plan and the
// plan's approval, its runs and pull requests). No stage is stored: the
// stepper is a reading of the task, and Gordon's status stays the truth.
import { workRun, type WorkRunFacts } from './commands';
import type { PlanApproval, PlanRevision } from './plan';
import { planAwaitsDecision } from './plan';
import { planKept, type PlanningActivity, type PlanningState } from './planning';
import { RUN_FINISHED } from './placeruns';
import type { RelatedTask, RunSummary, TaskStatus } from './thread';

export type Stage = 'DRAFT' | 'PLAN' | 'RUN' | 'REVIEW' | 'DONE' | 'WONT_DO';

/** What the stepper reads of a task. */
export interface StageFacts {
	status: TaskStatus;
	planning: Pick<PlanningActivity, 'state' | 'reason'> | null | undefined;
	plan: Pick<PlanRevision, 'revision' | 'shape' | 'keptAt'> | null;
	approval: Pick<PlanApproval, 'revision'> | null;
	/** The task's runs, the most recently created first (as the side query lists them). */
	runs: (Pick<RunSummary, 'family' | 'state' | 'createdAt'> & Partial<Pick<RunSummary, 'moved'>>)[];
	/** How many pull requests the task has. */
	pullRequests: number;
	/** The title of the first open task blocking it, if any: a queued start waits for it. */
	waitingFor?: string;
}

/** The planning states in which the task is at its Plan stage, as long as no run of its work was recorded: a request under way, answered, or failed (the planning panel retries it). */
const PLANNING_STAGE: PlanningState[] = ['WAITING_FOR_SESSION', 'PLANNING', 'NEEDS_YOUR_ANSWER', 'PLAN_READY', 'FAILED'];

/** The statuses of a settled blocker: it blocks nothing any more. */
const SETTLED: TaskStatus[] = ['DONE', 'WONT_DO'];

/** The open task among blockedBy with the lowest id (the board's queueBlockers rule); undefined when none is open. */
export function firstOpenBlocker(blockedBy: RelatedTask[]): RelatedTask | undefined {
	const open = blockedBy.filter((t) => !SETTLED.includes(t.status));
	return open.reduce<RelatedTask | undefined>((low, t) => (low === undefined || BigInt(t.id) < BigInt(low.id) ? t : low), undefined);
}

/** The runs of the task's own work (no plan run, no moved run: workRun), the most recent first. */
export function taskRuns<T extends WorkRunFacts>(runs: T[]): T[] {
	return runs.filter(workRun);
}

/** The task's latest run of its own work that is not finished; undefined when none is live. */
export function liveTaskRun<T extends Pick<RunSummary, 'family' | 'state'>>(runs: T[]): T | undefined {
	return taskRuns(runs).find((r) => r.state !== RUN_FINISHED);
}

/**
 * The stage a task is at: a closed task's close (Done, Won't do); a pull
 * request in review or ready to merge, Review; a queued start or a live
 * run, Run. A task back in the backlog or waiting on the owner reads
 * from what it holds: its pull request (Review); a planning request
 * under way, answered or failed, or a plan kept for later and still
 * undecided, before any run of its work (Plan); a run recorded, or a
 * children plan approved, whose subtasks do the running (Run); else
 * nothing was started yet (Draft).
 */
export function stageOf(f: StageFacts): Stage {
	switch (f.status) {
		case 'DONE':
			return 'DONE';
		case 'WONT_DO':
			return 'WONT_DO';
		case 'REVIEW':
		case 'READY_TO_MERGE':
			return 'REVIEW';
		case 'RUNNING':
		case 'QUEUED':
			return 'RUN';
	}
	const ran = taskRuns(f.runs).length > 0;
	if (f.pullRequests > 0) {
		return 'REVIEW';
	}
	if (!ran && f.planning && PLANNING_STAGE.includes(f.planning.state)) {
		return 'PLAN';
	}
	if (!ran && planKept(f.planning) && planAwaitsDecision(f.plan, f.approval)) {
		return 'PLAN';
	}
	if (ran || childrenApproved(f)) {
		return 'RUN';
	}
	return 'DRAFT';
}

/** Whether the task's children plan is approved: its subtasks run, the task itself never does. */
function childrenApproved(f: StageFacts): boolean {
	return f.plan?.shape === 'CHILDREN' && f.approval !== null;
}

/** How a step stands: passed, passed over without happening (no plan, no run, no review), the task's own, or still ahead. */
export type StepState = 'done' | 'skipped' | 'current' | 'upcoming';

/** How the current step's mark is drawn: the plan's tone, a live run's, a close's, or the accent for any other. */
export type StepTone = 'accent' | 'plan' | 'running' | 'success' | 'closed';

export interface Step {
	stage: Stage;
	label: string;
	state: StepState;
	/** More of the current step's state in words ("proposed", "queued"); '' for none. */
	detail: string;
	tone: StepTone;
}

/** The stages whose step, once passed, opens what it produced to read: the draft, the plan. */
const VIEWABLE: Stage[] = ['DRAFT', 'PLAN'];

/** Whether step opens a read-only view: a Draft or Plan step that happened (done); a current, skipped or upcoming one does not. */
export function stepViewable(step: Pick<Step, 'stage' | 'state'>): boolean {
	return step.state === 'done' && VIEWABLE.includes(step.stage);
}

/** The stepper's steps before its last (Done, or Won't do for a task closed so). */
const STEPS: Stage[] = ['DRAFT', 'PLAN', 'RUN', 'REVIEW'];

const STEP_LABELS: Record<Stage, string> = {
	DRAFT: 'Draft',
	PLAN: 'Plan',
	RUN: 'Run',
	REVIEW: 'Review',
	DONE: 'Done',
	WONT_DO: "Won't do"
};

const MINUTE_MS = 60_000;
const MINUTES_PER_HOUR = 60;

/** A live run's time so far: "<1 min", "12 min", "1 h 5 min". */
export function elapsedLabel(ms: number): string {
	const minutes = Math.floor(ms / MINUTE_MS);
	if (!(minutes >= 1)) {
		return '<1 min';
	}
	if (minutes < MINUTES_PER_HOUR) {
		return `${minutes} min`;
	}
	const hours = Math.floor(minutes / MINUTES_PER_HOUR);
	const rest = minutes % MINUTES_PER_HOUR;
	return rest === 0 ? `${hours} h` : `${hours} h ${rest} min`;
}

/** What the Plan step says of the planning request or the plan, while it is the current step. */
const PLANNING_DETAILS: Record<PlanningState, string> = {
	WAITING_FOR_SESSION: 'drafting…',
	PLANNING: 'drafting…',
	NEEDS_YOUR_ANSWER: 'question for you',
	PLAN_READY: 'proposed',
	SUPERSEDED: '',
	FAILED: 'failed'
};

/** The Plan step's label: "Plan", "Plan · v2", and a ✓ once a revision is approved. */
function planLabel(f: StageFacts): string {
	if (!f.plan) {
		return STEP_LABELS.PLAN;
	}
	const approved = f.approval !== null ? ' ✓' : '';
	return `${STEP_LABELS.PLAN} · v${f.plan.revision}${approved}`;
}

function planDetail(f: StageFacts): string {
	if (planKept(f.planning)) {
		return 'kept for later';
	}
	return f.planning ? PLANNING_DETAILS[f.planning.state] : '';
}

/** The Run step's label: "Run N · 12 min" while run N is live, "Run N" once one ran, "Run" before. */
function runLabel(f: StageFacts, now: number): string {
	const runs = taskRuns(f.runs);
	const live = liveTaskRun(f.runs);
	if (live) {
		return `${STEP_LABELS.RUN} ${runs.length} · ${elapsedLabel(now - Date.parse(live.createdAt))}`;
	}
	return runs.length > 0 ? `${STEP_LABELS.RUN} ${runs.length}` : STEP_LABELS.RUN;
}

function runDetail(f: StageFacts): string {
	if (f.status === 'QUEUED') {
		return f.waitingFor ? `starts when ${f.waitingFor} is done` : 'queued';
	}
	if (taskRuns(f.runs).length === 0 && childrenApproved(f)) {
		return 'subtasks';
	}
	return '';
}

/** Whether a step before the current one happened: a draft always did, a plan once one exists, a run once one was recorded (or an approved children plan's subtasks took it), a review once a pull request exists. */
function reached(stage: Stage, f: StageFacts): boolean {
	switch (stage) {
		case 'PLAN':
			return f.plan !== null;
		case 'RUN':
			return taskRuns(f.runs).length > 0 || childrenApproved(f);
		case 'REVIEW':
			return f.pullRequests > 0;
		default:
			return true;
	}
}

function currentTone(stage: Stage, f: StageFacts): StepTone {
	switch (stage) {
		case 'PLAN':
			return 'plan';
		case 'RUN':
			return liveTaskRun(f.runs) ? 'running' : 'accent';
		case 'DONE':
			return 'success';
		case 'WONT_DO':
			return 'closed';
		default:
			return 'accent';
	}
}

/**
 * The stepper's steps, in order: Draft, Plan, Run, Review, then Done or,
 * for a task closed as won't do, Won't do. Steps before the current one
 * are done when they happened and skipped when the task passed them
 * over; now is the clock a live run's time is read from.
 */
export function stageSteps(f: StageFacts, now: number): Step[] {
	const stage = stageOf(f);
	const order: Stage[] = [...STEPS, stage === 'WONT_DO' ? 'WONT_DO' : 'DONE'];
	const at = order.indexOf(stage);
	return order.map((s, i) => {
		const label = s === 'PLAN' ? planLabel(f) : s === 'RUN' ? runLabel(f, now) : STEP_LABELS[s];
		if (i < at) {
			return { stage: s, label, state: reached(s, f) ? 'done' : 'skipped', detail: '', tone: 'accent' };
		}
		if (i > at) {
			return { stage: s, label, state: 'upcoming', detail: '', tone: 'accent' };
		}
		const detail = s === 'PLAN' ? planDetail(f) : s === 'RUN' ? runDetail(f) : '';
		return { stage: s, label, state: 'current', detail, tone: currentTone(s, f) };
	});
}
