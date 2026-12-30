// A board card's presentation: its planning badge (never a running pod;
// "Plan kept" for a Backlog task whose plan was kept for later),
// its resolved agent, effort and resources (the task's own choice, else
// its project's default from newTaskOptions), and its one contextual
// primary action, by status. A card of the blocked lane (board.ts's
// Board.blocked) says what its blocker settling does: a Queued one starts by itself, any
// other still needs the owner's go; its blocker (board.ts's queueBlockers)
// is its exact wait reason. Gordon records no other reason (a capacity
// hold is never written to the task row), so a Queued card without one
// waits for an execution slot, read as such rather than invented detail.
// A card snoozed until a time, out of the inbox, says until when.
import type { BoardParentTask } from './board';
import { taskHref } from './inbox';
import { askFirstOffered, type NewTaskProject } from './newtask';
import { planKept, planNowOffered, planningPending, savedIdea, type PlanningActivity, type PlanningState } from './planning';
import type { CoreChoice, MemoryChoice, PullRequest, TaskSummary } from './thread';

/** A card's badge: never "running" for a planning request, whatever its
 * task's status. */
export interface CardBadge {
	text: string;
	tone: 'neutral' | 'info' | 'warning' | 'success';
}

/** A card's one contextual primary action; 'startNow' and 'planNow' send
 * at once (board.ts's BoardCommand), a link only navigates. */
export type CardAction =
	| { kind: 'link'; label: string; href: string }
	| { kind: 'planNow'; label: string }
	| { kind: 'startNow'; label: string };

const PLANNING_BADGE_TEXT: Partial<Record<PlanningState, string>> = {
	WAITING_FOR_SESSION: 'Waiting for project Session',
	PLANNING: 'Planning · Session',
	NEEDS_YOUR_ANSWER: 'Needs your answer',
	PLAN_READY: 'Plan ready',
	FAILED: 'Planning failed'
};

/** A Backlog card whose plan the owner kept for later (planKept). */
const PLAN_KEPT_BADGE_TEXT = 'Plan kept';

/** The badge a planning request shows, undefined once it is superseded:
 * a superseded request leaves no mark on the board, the task read as
 * whatever its status (and any earlier plan) otherwise shows. */
function planningBadge(planning: PlanningActivity | undefined): CardBadge | undefined {
	if (!planning) {
		return undefined;
	}
	const text = PLANNING_BADGE_TEXT[planning.state];
	if (!text) {
		return undefined;
	}
	const tone = planning.state === 'FAILED' ? 'warning' : planning.state === 'NEEDS_YOUR_ANSWER' || planning.state === 'PLAN_READY' ? 'info' : 'neutral';
	return { text, tone };
}

/** A blocked Queued card's badge: Gordon starts it once its blockers settle. */
export const STARTS_WHEN_UNBLOCKED = 'Starts when unblocked';
/** Any other blocked card's badge: its blockers settling starts nothing. */
export const NEEDS_GO_ONCE_UNBLOCKED = 'Needs your go once unblocked';

/** The badge of a card of the blocked lane, given its open blocker. */
function blockedBadge(task: Pick<TaskSummary, 'status'>, blocker: BoardParentTask | undefined): CardBadge {
	if (task.status !== 'QUEUED') {
		return { text: NEEDS_GO_ONCE_UNBLOCKED, tone: 'warning' };
	}
	return { text: blocker ? `${STARTS_WHEN_UNBLOCKED}: ${blocker.title}` : STARTS_WHEN_UNBLOCKED, tone: 'warning' };
}

/** The badge of task's card, given its planning activity (board.ts's
 * planningByTask), its open blocker (blockerByTask) and whether the board
 * holds it in its blocked lane; undefined for a status with nothing to
 * flag. */
export function cardBadge(
	task: Pick<TaskSummary, 'status' | 'snoozedUntil'>,
	planning: PlanningActivity | undefined,
	blocker: BoardParentTask | undefined,
	blocked = false
): CardBadge | undefined {
	if (task.status === 'BACKLOG' && planKept(planning)) {
		return { text: PLAN_KEPT_BADGE_TEXT, tone: 'info' };
	}
	const planned = planningBadge(planning);
	if (planned) {
		return planned;
	}
	if (blocked) {
		return blockedBadge(task, blocker);
	}
	if (task.snoozedUntil) {
		return { text: snoozedUntilText(task.snoozedUntil), tone: 'neutral' };
	}
	switch (task.status) {
		case 'QUEUED':
			return blocker ? { text: `Blocked by ${blocker.title}`, tone: 'warning' } : { text: 'Waiting for an execution slot', tone: 'neutral' };
		case 'RUNNING':
			return { text: 'Implementation', tone: 'info' };
		case 'REVIEW':
			return { text: 'Pull request open', tone: 'info' };
		case 'READY_TO_MERGE':
			return { text: 'Ready to merge', tone: 'success' };
		default:
			return undefined;
	}
}

/** The task's own cores and memory choices, and its project's agent,
 * effort, cores and memory defaults (one entry per configured project,
 * newTaskOptions): existing task, then project, then global and dispatch
 * (already resolved into newTaskOptions' defaults), the schema's own
 * precedence. */
export interface ProjectDefaults {
	agent: string | null;
	effort: string | null;
	cores: CoreChoice[];
	memory: MemoryChoice[];
	/** Whether the project has an ask lane, which Plan Now needs (askFirstOffered). */
	askLane: boolean;
}

/** Every configured project's defaults, by name. */
export function projectDefaults(options: readonly NewTaskProject[]): Map<string, ProjectDefaults> {
	return new Map(
		options.map((o) => [
			o.project,
			{ agent: o.defaultAgent, effort: o.defaultEffort, cores: o.cores, memory: o.memory, askLane: askFirstOffered(o) }
		])
	);
}

/** A task's resolved execution choices: its own override, else its
 * project's default; null when neither names one (an unconfigured
 * project, or a deployment with no cores/memory choices at all). */
export interface ResolvedChoices {
	agent: string | null;
	effort: string | null;
	cores: CoreChoice | null;
	memory: MemoryChoice | null;
}

export function resolvedChoices(
	task: Pick<TaskSummary, 'project' | 'agent' | 'effort' | 'cores' | 'memory'>,
	defaults: Map<string, ProjectDefaults>
): ResolvedChoices {
	const d = defaults.get(task.project);
	const cores = task.cores ? (d?.cores.find((c) => c.name === task.cores) ?? null) : (d?.cores.find((c) => c.default) ?? null);
	const memory = task.memory
		? (d?.memory.find((c) => c.name === task.memory) ?? null)
		: (d?.memory.find((c) => c.default) ?? null);
	return { agent: task.agent ?? d?.agent ?? null, effort: task.effort ?? d?.effort ?? null, cores, memory };
}

/** How many cores reads as a card's resolved detail: "1 core", "4 cores". */
function coresLabel(c: CoreChoice): string {
	return `${c.cores} core${c.cores === 1 ? '' : 's'}`;
}

/** The resolved agent, effort and resources, one line: "codex · high ·
 * 2 cores · 8Gi", "default agent" without one at all. */
export function resolvedSummary(r: ResolvedChoices): string {
	const parts = [r.agent ?? 'default agent'];
	if (r.effort) {
		parts.push(r.effort);
	}
	if (r.cores) {
		parts.push(coresLabel(r.cores));
	}
	if (r.memory) {
		parts.push(r.memory.memory);
	}
	return parts.join(' · ');
}

/** A timed snooze's badge: the day it ends, as the task page says it. */
export function snoozedUntilText(until: string): string {
	return `Snoozed until ${new Date(until).toLocaleDateString(undefined, { dateStyle: 'medium' })}`;
}

/** task's card's one contextual primary action (none for a Review task
 * whose pull request chip is the link; two for a saved idea:
 * Plan Now and Start Now, Plan Now only where planNowOffered, as on the
 * task page), given its planning activity, its Queued blocker, its
 * agent pull requests, its parent and whether its project has an ask
 * lane (ProjectDefaults.askLane; false while unknown). */
export function cardActions(
	task: Pick<TaskSummary, 'id' | 'title' | 'status' | 'mode' | 'archived' | 'deleted' | 'awaitingApproval'>,
	planning: PlanningActivity | undefined,
	blocker: BoardParentTask | undefined,
	pullRequests: readonly Pick<PullRequest, 'url'>[],
	parent?: BoardParentTask,
	askLane = false
): CardAction[] {
	const open = (label: string): CardAction[] => [{ kind: 'link', label, href: taskHref(task) }];
	if (task.awaitingApproval) {
		// Never Start Now or Plan Now: the scheduler never starts an agent's
		// subtask before the owner's go, whatever its own status reads.
		return [{ kind: 'link', label: parent ? 'Review parent plan' : 'Review proposal', href: taskHref(parent ?? task) }];
	}
	switch (task.status) {
		case 'BACKLOG':
			if (planningPending(planning)) {
				return open('View planning');
			}
			if (planning?.state === 'FAILED') {
				return open('Open task');
			}
			if (planKept(planning)) {
				return open('Review plan');
			}
			if (savedIdea(planning)) {
				const start: CardAction = { kind: 'startNow', label: 'Start Now' };
				return planNowOffered(task, planning, { askLane }) ? [{ kind: 'planNow', label: 'Plan Now' }, start] : [start];
			}
			return open('Open task');
		case 'QUEUED':
			return blocker ? [{ kind: 'link', label: 'View dependency', href: taskHref(blocker) }] : open('Open task');
		case 'RUNNING':
			return open('View run');
		case 'WAITING_ON_YOU':
			if (planning?.state === 'PLAN_READY') {
				return open('Review plan');
			}
			if (planning?.state === 'NEEDS_YOUR_ANSWER') {
				return open('Answer');
			}
			return open('Open task');
		case 'REVIEW':
		case 'READY_TO_MERGE': {
			// The card's and drawer's pull request chip already links it.
			return pullRequests.length > 0 ? [] : open('Open task');
		}
		default:
			return open('Open task');
	}
}
