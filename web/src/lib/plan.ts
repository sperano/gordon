// A task's plan: the revisions the project's ask Session proposes
// (propose_plan, read-only here) and the owner's review of the latest
// one. A one-task plan ("task" shape) runs the task itself; a children
// plan ("children" shape) splits into subtasks the task never runs
// itself. Both carry the same brief, acceptance criteria, exclusions and
// assumptions; only the execution choices differ in shape. Approving
// (approvePlan) or keeping (keepPlan) names the exact revision reviewed,
// so a later revision makes the sent one stale (plan-changed): the panel
// must not retry blindly, and must show the latest instead.
import { effortsOf, type NewTaskProject } from './newtask';
import { coresLabel, memoryLabel } from './resources';
import type { DescriptionFormat } from './description';
import type { CoreChoice, MemoryChoice } from './thread';
import { notDoneText, type Outcome } from './commands';
import { statusLabel, type TaskStatus } from './thread';

export type PlanShape = 'TASK' | 'CHILDREN';

/** A runnable task's execution choices; null in a revision means the inherited default. */
export interface PlanChoices {
	agent: string | null;
	effort: string | null;
	cores: string | null;
	memory: string | null;
}

/** One subtask a children plan creates, by its position (from 0). */
export interface PlanChild {
	position: number;
	title: string;
	brief: string;
	choices: PlanChoices;
	/** The positions of the earlier children this one waits for. */
	blockedBy: number[];
}

/** One immutable revision of a task's plan. */
export interface PlanRevision {
	revision: number;
	title: string;
	brief: string;
	outcome: string;
	scope: string;
	exclusions: string[];
	acceptanceCriteria: string[];
	assumptions: string[];
	openQuestions: string[];
	shape: PlanShape;
	/** The one-task plan's choices; null for a children plan. */
	task: PlanChoices | null;
	/** Why the plan is shaped as it is; null when empty or for a children plan. */
	rationale: string | null;
	children: PlanChild[];
	author: string;
	createdAt: string | null;
	/** When the owner last kept this revision for later (keepPlan), the task back in the backlog; null when it is not the revision kept. */
	keptAt: string | null;
}

/** The owner's approval of one revision of a task's plan. */
export interface PlanApproval {
	revision: number;
	approvedAt: string;
	resolved: PlanChoices[];
	applied: boolean;
	originalTitle: string | null;
	originalDescription: string | null;
	originalDescriptionFormat: DescriptionFormat | null;
}

/** Whether plan's revision still waits for the owner's decision: no approval names it (kept for later included). A plain boolean, not a type predicate: false holds for a decided plan too, not only for none. */
export function planAwaitsDecision(
	plan: Pick<PlanRevision, 'revision'> | null,
	approval: Pick<PlanApproval, 'revision'> | null
): boolean {
	return plan !== null && (approval === null || approval.revision !== plan.revision);
}

/** One revision's fields, as the plan and each of the plan's revisions read them. */
const REVISION_FIELDS = `revision title brief outcome scope exclusions acceptanceCriteria assumptions openQuestions shape
      task { agent effort cores memory }
      rationale
      children { position title brief choices { agent effort cores memory } blockedBy }
      author createdAt keptAt`;

/** The plan fields read on the task and its side query. */
export const PLAN_FIELDS = `plan {
      ${REVISION_FIELDS}
    }
    planRevisions {
      ${REVISION_FIELDS}
    }
    planApproval {
      revision approvedAt applied
      resolved { agent effort cores memory }
      originalTitle originalDescription originalDescriptionFormat
    }`;

/** The position's letter label: 0 "A", 25 "Z", 26 "AA", as a spreadsheet column. */
export function childLabel(position: number): string {
	let n = position;
	let label = '';
	do {
		label = String.fromCharCode(65 + (n % 26)) + label;
		n = Math.floor(n / 26) - 1;
	} while (n >= 0);
	return label;
}

/** children, in dependency layers: each layer's children are blocked only by an earlier layer's (or nothing), so a layer can start together once the one before it finishes. A child a cycle leaves out of every layer (the plan is otherwise well-formed) is never scheduled, so it is dropped rather than looped over forever. */
export function planLayers(children: readonly PlanChild[]): PlanChild[][] {
	const byPosition = new Map(children.map((c) => [c.position, c]));
	const remaining = new Set(children.map((c) => c.position));
	const layers: PlanChild[][] = [];
	while (remaining.size > 0) {
		const layer = [...remaining].filter((p) => byPosition.get(p)!.blockedBy.every((b) => !remaining.has(b)));
		if (layer.length === 0) {
			break;
		}
		layer.sort((a, b) => a - b);
		layers.push(layer.map((p) => byPosition.get(p)!));
		for (const p of layer) {
			remaining.delete(p);
		}
	}
	return layers;
}

/** How the children's dependencies read as a whole. */
export type PlanOrdering = 'none' | 'sequential' | 'parallel' | 'mixed';

/** Whether the children run one after another (each after the one before it), all together (none blocked), or a mix; "none" for zero or one child. */
export function planOrdering(children: readonly PlanChild[]): PlanOrdering {
	if (children.length <= 1) {
		return 'none';
	}
	if (children.every((c) => c.blockedBy.length === 0)) {
		return 'parallel';
	}
	const sorted = [...children].sort((a, b) => a.position - b.position);
	const sequential = sorted.every((c, i) =>
		i === 0 ? c.blockedBy.length === 0 : c.blockedBy.length === 1 && c.blockedBy[0] === sorted[i - 1].position
	);
	return sequential ? 'sequential' : 'mixed';
}

/** Names joined in prose: "A", "A and B", "A, B and C". */
function joinNames(names: readonly string[]): string {
	if (names.length <= 1) {
		return names.join('');
	}
	return `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`;
}

/** "A starts first", "A and B start first", or "" for no children. */
export function startsFirstLabel(children: readonly PlanChild[]): string {
	const first = children.filter((c) => c.blockedBy.length === 0).map((c) => childLabel(c.position));
	if (first.length === 0) {
		return '';
	}
	return `${joinNames(first)} ${first.length === 1 ? 'starts' : 'start'} first`;
}

/** The compact summary line above a children plan's rows: "3 tasks · sequential · A starts first.". */
export function planSummaryLine(children: readonly PlanChild[]): string {
	if (children.length === 0) {
		return '';
	}
	const what = children.length === 1 ? '1 task' : `${children.length} tasks`;
	const ordering = planOrdering(children);
	const parts = [what, ordering === 'none' ? '' : ordering === 'mixed' ? 'mixed dependencies' : ordering, startsFirstLabel(children)];
	return `${parts.filter((p) => p !== '').join(' · ')}.`;
}

/** A choice's label, by which field it names ('agent' and 'effort' show the inherited name plainly; 'cores' and 'memory' resolve the configured default's value). */
export interface ResolvedChoices {
	agent: string;
	effort: string;
	cores: string;
	memory: string;
}

/** How no agent or effort reads: there is no configured default's value to show, only that one is taken. */
const DEFAULT_AGENT_LABEL = 'the default agent';
const DEFAULT_EFFORT_LABEL = 'default effort';

/**
 * choices resolved for display, never the bare word "Default": cores and
 * memory read the configured default's value (coresLabel, memoryLabel);
 * the agent reads the revision's, else the project's default agent, else
 * that none is configured; the effort reads the revision's, else the
 * resolved agent's own first configured effort, else that none is.
 * project is undefined while its options have not loaded yet (coresLabel
 * and memoryLabel still resolve from the task's own configured choices).
 */
export function resolveChoices(
	choices: PlanChoices | null,
	project: NewTaskProject | undefined,
	coreChoices: readonly CoreChoice[],
	memoryChoices: readonly MemoryChoice[]
): ResolvedChoices {
	const agent = choices?.agent ?? project?.defaultAgent ?? DEFAULT_AGENT_LABEL;
	const efforts = project ? effortsOf(project, choices?.agent ?? '') : [];
	const effort = choices?.effort ?? efforts[0] ?? DEFAULT_EFFORT_LABEL;
	return {
		agent,
		effort,
		cores: coresLabel(coreChoices, choices?.cores ?? null),
		memory: memoryLabel(memoryChoices, choices?.memory ?? null)
	};
}

/** What a kept revision, or a recorded keepPlan, shows above its actions: still approvable, from the backlog. */
export const PLAN_KEPT_TEXT = 'Kept for later: the task is back in the backlog. Approve it, or ask for changes, whenever you are ready.';

/** The refusal of a plan command sent on a revision a later one replaced. */
export const PLAN_CHANGED_REASON = 'plan-changed';

/** What the panel shows for plan-changed instead of the generic refusal text. */
export const PLAN_CHANGED_TEXT = 'Plan changed; review the latest version.';

/** The refusals of a plan command that read as their own words (planRefusalText), by reason. */
export const PLAN_REFUSAL_TEXTS: Readonly<Record<string, string>> = {
	[PLAN_CHANGED_REASON]: PLAN_CHANGED_TEXT,
	'plan-approved': 'Already approved: this revision of the plan was approved before.',
	'in-progress': 'In progress: the task has started, so its plan can no longer be approved.'
};

/** A plan command's outcome, in words: plan-changed, plan-approved and in-progress read as PLAN_REFUSAL_TEXTS; any other refusal or failure as notDoneText; "" while waiting or once recorded (the caller then reads the task's status instead). */
export function planRefusalText(o: Outcome): string {
	if (o.state === 'refused' && Object.hasOwn(PLAN_REFUSAL_TEXTS, o.reason)) {
		return PLAN_REFUSAL_TEXTS[o.reason];
	}
	return o.state === 'refused' || o.state === 'failed' ? notDoneText(o) : '';
}

/**
 * What a recorded approve-plan shows: a children plan gets no run of its
 * own (its approved subtasks are queued or held by their dependencies, the
 * scheduler's to start), so it reads the same whatever the task's own
 * status; a one-task plan starts the task itself, read from its status:
 * "Starting…" while it is still BACKLOG (the task sync has not caught up
 * with the approval yet), "Queued" (with its open blockers, if any) or
 * "Running", or, once the task has moved past running, its own status
 * label (REVIEW, READY_TO_MERGE, DONE, WONT_DO, WAITING_ON_YOU).
 */
export function planApprovedLine(shape: PlanShape, status: TaskStatus, openBlockers: number): string {
	if (shape === 'CHILDREN') {
		return 'Approved: its subtasks are queued, and start as their dependencies allow.';
	}
	if (status === 'RUNNING') {
		return 'Running.';
	}
	if (status === 'QUEUED') {
		return openBlockers > 0 ? `Queued · blocked by ${openBlockers} open ${openBlockers === 1 ? 'task' : 'tasks'}.` : 'Queued.';
	}
	if (status === 'BACKLOG') {
		return 'Starting…';
	}
	const label = statusLabel(status);
	return label.charAt(0).toUpperCase() + label.slice(1) + '.';
}
