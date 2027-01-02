// A task's planning activity: the owner's request for a plan from the
// project's Session (Plan), read-only here (planNow and
// cancelPlanning, commands.ts). It is no task status and no mode
// (internal/route/planning.go): the request moves through
// waiting-for-Session, planning, then an answer (needs an answer, or a
// plan ready for review in PlanPanel), ends superseded by the owner, or
// fails without reaching a plan.
import { notDoneText, type Outcome } from './commands';
import type { TaskSummary } from './thread';

export type PlanningState = 'WAITING_FOR_SESSION' | 'PLANNING' | 'NEEDS_YOUR_ANSWER' | 'PLAN_READY' | 'SUPERSEDED' | 'FAILED';

/** A task's latest planning request (Task.planning); null when never planned. */
export interface PlanningActivity {
	state: PlanningState;
	/** Why it was superseded or failed; null otherwise. */
	reason: string | null;
	requestedAt: string;
	updatedAt: string;
	/** The plan's latest revision when the request was made, 0 without a plan: a newer revision answers this request. */
	baseRevision: number;
}

/** The planning fields the task query and its side query read. */
export const PLANNING_FIELDS = 'planning { state reason requestedAt updatedAt baseRevision }';

/** The panel's steps, in order, while a request is open (not superseded or failed); the panel itself hides once PLAN_READY is reached, so that step shows as upcoming but is never current. */
export const PLANNING_STEPS: readonly { state: PlanningState; label: string }[] = [
	{ state: 'WAITING_FOR_SESSION', label: 'Waiting for project Session' },
	{ state: 'PLANNING', label: 'Planning' },
	{ state: 'NEEDS_YOUR_ANSWER', label: 'Needs your answer' },
	{ state: 'PLAN_READY', label: 'Plan ready' }
];

/** Whether the panel shows a step-by-step request: every state but the ones the owner or a failure ended. */
export function planningInProgress(state: PlanningState): boolean {
	return state !== 'SUPERSEDED' && state !== 'FAILED';
}

/** Whether the panel offers Cancel planning: while the request is open (planningInProgress) and its plan is not done yet; a ready plan is approved, changed or kept as a draft in PlanPanel instead. */
export function planningCancellable(state: PlanningState): boolean {
	return planningInProgress(state) && state !== 'PLAN_READY';
}

/** One planning request at one point of its life (its state, requestedAt and updatedAt), to tell whether it moved on since; null when never planned. */
export function planningStamp(planning: PlanningActivity | null | undefined): string | null {
	return planning ? `${planning.state}|${planning.requestedAt}|${planning.updatedAt}` : null;
}

/** Whether the owner waits on a revised plan: the latest request is open (planningCancellable) and made on the revision shown or a later one, so no revision answers it yet. PlanPanel hides its actions until then; a failed or cancelled request gives them back. */
export function planRevisionAwaited(planning: PlanningActivity | null | undefined, shownRevision: number): boolean {
	return !!planning && planningCancellable(planning.state) && shownRevision <= planning.baseRevision;
}

/** Whether the revision shown already answers the latest request while its turn is still open: a plan proposed before the Session finished (a first Plan Now's revision 1 while still PLANNING). PlanPanel hides its actions until the turn ends, without claiming changes were requested. */
export function planFinishing(planning: PlanningActivity | null | undefined, shownRevision: number): boolean {
	return !!planning && planningCancellable(planning.state) && shownRevision > planning.baseRevision;
}

/** Why a planning request fails: on its Session, session-unavailable (route.PlanningReasonUnavailable) and turn-ended (route.PlanningReasonTurnEnded); on the plan run a busy Session handed it to, run-refused, run-failed and run-gone (route.PlanningReasonRun*). */
const FAILED_REASON_TEXT: Record<string, string> = {
	'session-unavailable': 'The project Session is unavailable.',
	'turn-ended': "The project Session's turn ended without finishing.",
	'run-refused': 'Its plan run could not be started.',
	'run-failed': 'Its plan run failed.',
	'run-gone': 'Its plan run was stopped before it finished.'
};

/** Why a failed request stopped, in words; the bare reason when it names no known one. */
export function planningFailedText(reason: string | null): string {
	return (reason && FAILED_REASON_TEXT[reason]) || reason || 'The project Session could not be reached.';
}

/** What a planning command's outcome reads as under the panel's line: refused or failed text (notDoneText); "" while waiting or once recorded. */
export function planningOutcomeText(o: Outcome): string {
	return o.state === 'refused' || o.state === 'failed' ? notDoneText(o) : '';
}

/** Whether a task is a saved idea as planning goes: never planned, or its last request superseded by the owner. A failed request is the planning panel's to retry. */
export function savedIdea(planning: PlanningActivity | null | undefined): boolean {
	return !planning || planning.state === 'SUPERSEDED';
}

/** kept (route.PlanningReasonKept): the reason a request is superseded once its plan is kept for later (keepPlan). */
export const PLANNING_REASON_KEPT = 'kept';

/** Whether the latest request ended with its plan kept for later (keepPlan): the task is back in the backlog, its plan still approvable. */
export function planKept(planning: Pick<PlanningActivity, 'state' | 'reason'> | null | undefined): boolean {
	return planning?.state === 'SUPERSEDED' && planning.reason === PLANNING_REASON_KEPT;
}

/** Whether a planning request is under way, before the Session answered: no Plan is offered then, and the board card offers no Dispatch either (the planning panel offers Cancel planning); the task page keeps its Dispatch, whose start supersedes the request. */
export function planningPending(planning: PlanningActivity | null | undefined): boolean {
	return planning?.state === 'WAITING_FOR_SESSION' || planning?.state === 'PLANNING';
}

/** What else is known of a task that Plan depends on; the board knows only askLane, and Gordon still decides. */
export interface PlanNowFacts {
	/** Whether its project has an ask lane (NewTaskProject.modes has ASK): its Session drafts the plan. Unknown (not loaded) withholds Plan. */
	askLane?: boolean;
	/** Whether a revision of its plan is approved. */
	planApproved?: boolean;
	/** Whether a run of its work counts (workRun: a moved run does not). */
	hasRuns?: boolean;
	/** Whether its work runs are all moved runs (onlyMovedRuns): Gordon plans it waiting on you too, the status its move left. */
	onlyMovedRuns?: boolean;
}

/**
 * Whether Plan applies to task: a saved idea (savedIdea) in the
 * backlog (or waiting on you, its only runs moved runs), a do task, neither archived, deleted nor an agent's subtask
 * awaiting the owner's go, in a project with an ask lane, with no
 * approved plan and no run recorded. The router (cmdPlanNow) refuses it in every other case; the board and
 * the task page both offer it from this one test.
 */
export function planNowOffered(
	task: Pick<TaskSummary, 'status' | 'mode' | 'archived' | 'deleted' | 'awaitingApproval'>,
	planning: PlanningActivity | null | undefined,
	facts: PlanNowFacts = {}
): boolean {
	return (
		(task.status === 'BACKLOG' || (task.status === 'WAITING_ON_YOU' && facts.onlyMovedRuns === true)) &&
		task.mode === 'DO' &&
		!task.archived &&
		!task.deleted &&
		!task.awaitingApproval &&
		savedIdea(planning) &&
		facts.askLane === true &&
		!facts.planApproved &&
		!facts.hasRuns
	);
}
