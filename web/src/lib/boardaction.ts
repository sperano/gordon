// A board card's presentation: its planning badge (never a running pod;
// "Plan kept" for a Backlog task whose plan was kept for later),
// its resolved agent, effort and resources (the task's own choice, else
// its project's default from newTaskOptions), and its contextual actions.
// A card shows only what its lane, column and title link do not: a card
// of the starts-after-blockers lane (board.ts's Board.blocked, Queued
// tasks only) says which blocker's end starts it, a Backlog or Waiting on
// you card an open task blocks says what blocks it (board.ts's
// queueBlockers, the exact reason: Gordon records no other), and a card
// snoozed until a time, out of the inbox, says until when.
import type { BoardParentTask } from './board';
import { DISPATCH, taskHref } from './inbox';
import { askFirstOffered, type NewTaskProject } from './newtask';
import { planKept, planNowOffered, planningPending, savedIdea, type PlanningActivity, type PlanningState } from './planning';
import type { CoreChoice, MemoryChoice, TaskSummary } from './thread';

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
	| { kind: 'startNow'; label: string }
	| { kind: 'cancelStart'; label: string };

const PLANNING_BADGE_TEXT: Partial<Record<PlanningState, string>> = {
	NEEDS_YOUR_ANSWER: 'Needs your answer',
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
	const tone = planning.state === 'FAILED' ? 'warning' : 'info';
	return { text, tone };
}

/** A blocked Queued card's badge without a blocker to name (snoozed until
 * unblocked): Gordon starts it once its blockers settle. */
export const STARTS_WHEN_UNBLOCKED = 'Starts when unblocked';

/** The start of a task an open task blocks: Gordon queues it, and it
 * starts by itself once its blockers are done. */
export const START_WHEN_UNBLOCKED = 'Start when unblocked';

/** What Start does on a task an open task blocks. */
export const START_WHEN_UNBLOCKED_HINT = 'Queue the task: its agent starts by itself once every task blocking it is done';

/** The cancel of a queued start, from its card: the task goes back to the backlog. */
export const DONT_START = "Don't start";

/** " (+N more)" after a blocker's title, for the open blockers beyond it. */
function moreBlockers(openBlockers: number | undefined): string {
	const more = (openBlockers ?? 0) - 1;
	return more > 0 ? ` (+${more} more)` : '';
}

/** The badge of a card of the starts-after-blockers lane, given its open
 * blocker: the task it waits for, and how many more. Only a Queued task
 * is in the lane; any other card says nothing. */
function blockedBadge(task: Pick<TaskSummary, 'status' | 'openBlockers'>, blocker: BoardParentTask | undefined): CardBadge | undefined {
	if (task.status !== 'QUEUED') {
		return undefined;
	}
	if (!blocker) {
		return { text: STARTS_WHEN_UNBLOCKED, tone: 'warning' };
	}
	return { text: `Starts when ${blocker.title} is done${moreBlockers(task.openBlockers)}`, tone: 'warning' };
}

/** The badge of a card an open task blocks outside the lane (a Backlog or
 * Waiting on you one, which only the owner starts): what blocks it. */
function blockedByBadge(task: Pick<TaskSummary, 'openBlockers'>, blocker: BoardParentTask): CardBadge {
	return { text: `Blocked by ${blocker.title}${moreBlockers(task.openBlockers)}`, tone: 'warning' };
}

/** The badge of task's card, given its planning activity (board.ts's
 * planningByTask), its open blocker (blockerByTask) and whether the board
 * holds it in its blocked lane; undefined for a status with nothing to
 * flag. */
export function cardBadge(
	task: Pick<TaskSummary, 'status' | 'snoozedUntil' | 'openBlockers'>,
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
	const snoozed = snoozedBadge(task);
	if (snoozed) {
		return snoozed;
	}
	return blocker ? blockedByBadge(task, blocker) : undefined;
}

function snoozedBadge(task: Pick<TaskSummary, 'snoozedUntil'>): CardBadge | undefined {
	return task.snoozedUntil ? { text: snoozedUntilText(task.snoozedUntil), tone: 'neutral' } : undefined;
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
	/** Whether the project has an ask lane, which Plan needs (askFirstOffered). */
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

/** task's card's contextual actions: Plan and Dispatch for a saved idea
 * (Plan only where planNowOffered, as on the task page; Dispatch reads
 * Start when unblocked while an open task blocks it), View dependency
 * and Don't start for a Queued task's open blocker, Review parent plan
 * for a proposed subtask; none otherwise, a link to the card's own task
 * being its title.
 * Given its planning activity, its Queued blocker, its parent and
 * whether its project has an ask lane (ProjectDefaults.askLane; false
 * while unknown). */
export function cardActions(
	task: Pick<TaskSummary, 'id' | 'title' | 'status' | 'mode' | 'archived' | 'deleted' | 'awaitingApproval' | 'openBlockers'>,
	planning: PlanningActivity | undefined,
	blocker: BoardParentTask | undefined,
	parent?: BoardParentTask,
	askLane = false
): CardAction[] {
	if (task.awaitingApproval) {
		// Never Dispatch or Plan: the scheduler never starts an agent's
		// subtask before the owner's go, whatever its own status reads.
		// A parent's plan is another task's page; a standalone proposal's
		// own page is its title link.
		return parent ? [{ kind: 'link', label: 'Review parent plan', href: taskHref(parent) }] : [];
	}
	if (task.status === 'QUEUED' && blocker) {
		const view: CardAction = { kind: 'link', label: 'View dependency', href: taskHref(blocker) };
		return task.archived ? [view] : [view, { kind: 'cancelStart', label: DONT_START }];
	}
	if (task.status !== 'BACKLOG' || planningPending(planning) || planning?.state === 'FAILED' || planKept(planning) || !savedIdea(planning)) {
		// Every other action would open the card's own task, which its
		// title link already does.
		return [];
	}
	const start: CardAction = { kind: 'startNow', label: startLabel(task) };
	return planNowOffered(task, planning, { askLane }) ? [{ kind: 'planNow', label: 'Plan' }, start] : [start];
}

/** What a start of task is called: Start when unblocked while an open
 * task blocks it (Gordon queues it), else Dispatch. */
export function startLabel(task: Pick<TaskSummary, 'openBlockers'>): string {
	return (task.openBlockers ?? 0) > 0 ? START_WHEN_UNBLOCKED : DISPATCH;
}

/** specs (commands.ts rowCommands) with their start named for a task
 * openBlockers open tasks block: Start when unblocked, which queues it,
 * where there is one; unchanged otherwise. */
export function blockedStart<T extends { command: string; label: string; hint: string }>(specs: T[], openBlockers: number): T[] {
	if (openBlockers <= 0) {
		return specs;
	}
	return specs.map((s) => (s.command === 'startTask' ? { ...s, label: START_WHEN_UNBLOCKED, hint: START_WHEN_UNBLOCKED_HINT } : s));
}
